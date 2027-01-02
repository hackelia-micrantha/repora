package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"repoctl/internal/config"
	"repoctl/internal/journal"
	"repoctl/internal/promotion"
	"repoctl/internal/status"
)

func runFromMirror(command string, args []string) int {
	err := fromMirror(command, args, os.Stdout)
	if err != nil {
		fmt.Fprintln(os.Stderr, "repoctl:", err)
		return 1
	}
	return 0
}

func fromMirror(command string, args []string, out io.Writer) error {
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	configFile := flags.String("f", "repora.yaml", "repository configuration")
	var repo, source, planFile string
	var dry bool
	applying := command == "apply-from-mirror"
	if applying {
		flags.StringVar(&planFile, "plan-file", "", "reviewed fast-forward plan")
		flags.BoolVar(&dry, "dry-run", false, "validate the reviewed plan without pushing")
	} else {
		flags.StringVar(&repo, "repo", "", "repository ID")
		flags.StringVar(&source, "from", "", "configured source mirror as provider:path")
	}
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected positional arguments")
	}
	var reviewed promotion.Plan
	if applying {
		if planFile == "" {
			return fmt.Errorf("--plan-file is required")
		}
		f, err := os.Open(planFile)
		if err != nil {
			return err
		}
		defer f.Close()
		dec := json.NewDecoder(f)
		dec.DisallowUnknownFields()
		if err = dec.Decode(&reviewed); err != nil {
			return err
		}
		if err = dec.Decode(new(any)); err != io.EOF {
			return fmt.Errorf("unexpected data after plan")
		}
		if reviewed.Kind != promotion.Kind || reviewed.Version != 1 {
			return fmt.Errorf("expected a version 1 fast-forward-from-mirror plan")
		}
		repo, source = reviewed.Repo, reviewed.Source.Identity
	}
	if repo == "" || source == "" {
		return fmt.Errorf("both repository ID and source mirror are required")
	}
	spec, err := config.Load(*configFile)
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "repora-promotion-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	session := promotion.Session{Dir: dir}
	if err = session.Git.InitObservation(dir); err != nil {
		return err
	}
	p, err := session.Observe(spec, repo, source)
	if err != nil {
		return err
	}
	if !applying {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		if err = enc.Encode(p); err != nil {
			return err
		}
		if p.State == status.StateDiverged {
			return fmt.Errorf("diverged branches require reconciliation")
		}
		return nil
	}
	if err = p.CheckReviewed(reviewed); err != nil {
		return err
	}
	if dry {
		if err = session.CheckHeads(reviewed); err != nil {
			return err
		}
		_, err = fmt.Fprintln(out, "Verified reviewed fast-forward.")
		return err
	}
	id, writer, err := newJournalContext(*configFile)
	if err != nil {
		return err
	}
	intent, err := writer.WritePromotion(id, journal.PhaseIntent, reviewed, "")
	if err != nil {
		return fmt.Errorf("record promotion intent: %w", err)
	}
	fmt.Fprintln(os.Stderr, "Promotion intent:", intent)
	pushErr := session.Execute(reviewed)
	outcome := "APPLIED"
	if pushErr != nil {
		outcome = "UNCONFIRMED"
	}
	result, err := writer.WritePromotion(id, journal.PhaseResult, reviewed, outcome)
	if err != nil {
		return errors.Join(pushErr, fmt.Errorf("record promotion result after execution: %w; inspect canonical before retry", err))
	}
	if pushErr != nil {
		return fmt.Errorf("promotion unconfirmed (%s): %w", result, pushErr)
	}
	_, err = fmt.Fprintf(out, "Fast-forwarded %s %s to %s (%s)\n", p.Target.Identity, p.Target.Branch, p.Source.OID, result)
	return err
}
