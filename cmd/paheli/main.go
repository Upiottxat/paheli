package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"paheli/internal/config"
	"paheli/internal/creator"
	"paheli/internal/llm"
	"paheli/internal/news"
	"paheli/internal/player"
	"paheli/internal/policy"
	"paheli/internal/reflector"
	"paheli/internal/runner"
	"paheli/internal/schema"
)

func main() {
	if err := run(context.Background(), os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: paheli <fetch|train|final|ablation|validate> [flags]")
	}
	cmd := args[0]
	rest := args[1:]

	switch cmd {
	case "fetch":
		return runFetch(ctx, rest)
	case "train":
		return runTrain(ctx, rest)
	case "final":
		return runFinal(ctx, rest)
	case "ablation":
		return runAblation(ctx, rest)
	case "validate":
		return runValidate(rest)
	default:
		return fmt.Errorf("unknown command %q (expected fetch|train|final|ablation|validate)", cmd)
	}
}

func parseDates(raw string) ([]string, error) {
	var dates []string
	for _, s := range strings.Split(raw, ",") {
		d := strings.TrimSpace(s)
		if d == "" {
			continue
		}
		if _, err := time.Parse("2006-01-02", d); err != nil {
			return nil, fmt.Errorf("invalid date %q: expected YYYY-MM-DD", d)
		}
		dates = append(dates, d)
	}
	if len(dates) == 0 {
		return nil, fmt.Errorf("--dates is required")
	}
	return dates, nil
}

func runFetch(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("fetch", flag.ContinueOnError)
	envPath := fs.String("env", ".env", "path to .env file")
	datesRaw := fs.String("dates", "", "comma-separated YYYY-MM-DD dates")
	cacheDir := fs.String("dir", "data/news", "news cache directory")
	perTopic := fs.Int("per-topic", 8, "articles per topic")
	refresh := fs.Bool("refresh", false, "re-fetch even if cached")
	if err := fs.Parse(args); err != nil {
		return err
	}
	dates, err := parseDates(*datesRaw)
	if err != nil {
		return err
	}
	cfg, err := config.Load(*envPath)
	if err != nil {
		return err
	}
	fetcher := news.NewFetcher(cfg.GuardianAPIKey, cfg.NewsTZ, time.Duration(cfg.TimeoutSec)*time.Second)
	for _, d := range dates {
		if !*refresh {
			if b, err := news.LoadBundle(*cacheDir, d); err == nil {
				fmt.Printf("cached %s: %d articles (%s)\n", d, len(b.Articles), b.Provider)
				continue
			}
		}
		b, err := fetcher.FetchDay(ctx, d, *perTopic)
		if err != nil {
			return fmt.Errorf("fetch %s: %w", d, err)
		}
		if err := news.SaveBundle(*cacheDir, b); err != nil {
			return err
		}
		fmt.Printf("fetched %s: %d articles (%s) -> %s\n", d, len(b.Articles), b.Provider, news.BundlePath(*cacheDir, d))
	}
	return nil
}

func buildEngine(envPath, cacheDir string) (*runner.Engine, *llm.Client, error) {
	cfg, err := config.Load(envPath)
	if err != nil {
		return nil, nil, err
	}
	if err := cfg.ValidateLLM(); err != nil {
		return nil, nil, err
	}
	client := llm.New(cfg.LLMBaseURL, cfg.LLMAPIKey, time.Duration(cfg.TimeoutSec)*time.Second, cfg.MaxRetries)
	fetcher := news.NewFetcher(cfg.GuardianAPIKey, cfg.NewsTZ, 30*time.Second)
	loader := func(ctx context.Context, date string) (news.DayBundle, error) {
		if b, err := news.LoadBundle(cacheDir, date); err == nil {
			return b, nil
		}
		b, err := fetcher.FetchDay(ctx, date, 8)
		if err != nil {
			return news.DayBundle{}, err
		}
		_ = news.SaveBundle(cacheDir, b)
		return b, nil
	}
	return &runner.Engine{
		Creator:   creator.New(client, cfg.CreatorModel),
		Player:    player.New(client, cfg.PlayerModel),
		Reflector: reflector.New(client, cfg.ReflectorModel),
		LoadNews:  loader,
	}, client, nil
}

func runTrain(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("train", flag.ContinueOnError)
	envPath := fs.String("env", ".env", "path to .env file")
	datesRaw := fs.String("dates", "", "comma-separated YYYY-MM-DD dates")
	cacheDir := fs.String("news-dir", "data/news", "news cache directory")
	outDir := fs.String("out", "runs/train", "output directory")
	if err := fs.Parse(args); err != nil {
		return err
	}
	dates, err := parseDates(*datesRaw)
	if err != nil {
		return err
	}
	eng, client, err := buildEngine(*envPath, *cacheDir)
	if err != nil {
		return err
	}
	log, finalPol, err := eng.Train(ctx, dates, *outDir)
	if err != nil {
		return err
	}
	fmt.Printf("training complete: %d rounds, final policy v%d\n", len(log.Rounds), finalPol.Version)
	for _, r := range log.Rounds {
		fmt.Printf("  round-%d (%s): sports=%d entertainment=%d current_affairs=%d loss=%d\n",
			r.Round, r.NewsDate, r.Scores["sports_fan"], r.Scores["entertainment_fan"], r.Scores["current_affairs_fan"], r.Loss)
	}
	fmt.Printf("usage: %+v\n", client.Usage())
	return nil
}

func runFinal(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("final", flag.ContinueOnError)
	envPath := fs.String("env", ".env", "path to .env file")
	policyPath := fs.String("policy", "runs/train/policies/policy_v5.json", "path to frozen policy JSON")
	datesRaw := fs.String("dates", "", "comma-separated YYYY-MM-DD dates")
	cacheDir := fs.String("news-dir", "data/news", "news cache directory")
	outDir := fs.String("out", "runs/final", "output directory")
	if err := fs.Parse(args); err != nil {
		return err
	}
	dates, err := parseDates(*datesRaw)
	if err != nil {
		return err
	}
	pol, err := policy.Load(*policyPath)
	if err != nil {
		return err
	}
	eng, client, err := buildEngine(*envPath, *cacheDir)
	if err != nil {
		return err
	}
	puzzles, err := eng.Final(ctx, pol, dates, *outDir)
	if err != nil {
		return err
	}
	for _, p := range puzzles {
		fmt.Printf("wrote %s/%s.json (%s)\n", *outDir, p.PuzzleID, p.NewsDate)
	}
	fmt.Printf("usage: %+v\n", client.Usage())
	return nil
}

func runAblation(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("ablation", flag.ContinueOnError)
	envPath := fs.String("env", ".env", "path to .env file")
	v0Path := fs.String("v0", "runs/train/policies/policy_v0.json", "baseline v0 policy JSON")
	v5Path := fs.String("v5", "runs/train/policies/policy_v5.json", "learned v5 policy JSON")
	datesRaw := fs.String("dates", "", "comma-separated YYYY-MM-DD dates")
	cacheDir := fs.String("news-dir", "data/news", "news cache directory")
	outPath := fs.String("out", "runs/final/ablation.json", "ablation JSON output path")
	if err := fs.Parse(args); err != nil {
		return err
	}
	dates, err := parseDates(*datesRaw)
	if err != nil {
		return err
	}
	v0, err := policy.Load(*v0Path)
	if err != nil {
		return err
	}
	v5, err := policy.Load(*v5Path)
	if err != nil {
		return err
	}
	eng, _, err := buildEngine(*envPath, *cacheDir)
	if err != nil {
		return err
	}
	rep, err := eng.Ablation(ctx, v0, v5, dates, *outPath)
	if err != nil {
		return err
	}
	fmt.Printf("ablation: v0_avg_loss=%.2f (gave_up=%d) vs v5_avg_loss=%.2f (gave_up=%d) improved=%v\n",
		rep.V0AvgLoss, rep.V0GaveUp, rep.V5AvgLoss, rep.V5GaveUp, rep.Improved)
	return nil
}

func runValidate(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: paheli validate <puzzle.json> [more.json ...]")
	}
	failed := false
	for _, f := range args {
		p, err := schema.LoadPuzzle(f)
		if err != nil {
			fmt.Printf("FAIL %s: %v\n", f, err)
			failed = true
			continue
		}
		errs := schema.Validate(p)
		if len(errs) > 0 {
			fmt.Printf("FAIL %s\n", f)
			for _, e := range errs {
				fmt.Printf("  - %s\n", e)
			}
			failed = true
			continue
		}
		fmt.Printf("PASS %s\n", f)
	}
	if failed {
		return fmt.Errorf("validation failed")
	}
	return nil
}
