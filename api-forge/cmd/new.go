package cmd

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/AdamGabriel1/go-web-services/api-forge/internal/engine"
	"github.com/AdamGabriel1/go-web-services/api-forge/internal/hooks"
	"github.com/AdamGabriel1/go-web-services/api-forge/internal/tui"
	"github.com/AdamGabriel1/go-web-services/api-forge/internal/validate"
	"github.com/AdamGabriel1/go-web-services/api-forge/templates"
	"github.com/spf13/cobra"
)

// errMissingStack is a typed sentinel so missing --stack maps to exit code 2
// (validation) rather than 1 (generic).
var errMissingStack = fmt.Errorf("%w: --stack is required in non-interactive mode", validate.ErrInvalidName)

func newNewCmd() *cobra.Command {
	var (
		stack          string
		auth           string
		db             string
		ci             string
		docker         bool
		out            string
		dryRun         bool
		noHooks        bool
		force          bool
		forceOverwrite bool
		yes            bool
		vars           []string
	)
	c := &cobra.Command{
		Use:   "new <name>",
		Short: "Scaffold a new backend project",
		Long: `Generates the initial directory structure for a backend project from the
embedded templates. Supports both flag-based (CI-friendly) and interactive
(Bubbletea) modes.

Examples:
  api-forge new myapi --stack=fastify --docker
  api-forge new myapi --stack=fastify --auth=jwt --db=postgres --docker --ci=github --no-hooks
  api-forge new myapi --stack=gin --dry-run
  api-forge new myapi`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			ctx := context.Background()

			// Parse --var k=value pairs.
			varsMap, err := parseVars(vars)
			if err != nil {
				return err
			}

			name := ""
			if len(args) > 0 {
				name = args[0]
			}

			// If user gave no name AND no stack AND we have a TTY → run TUI.
			// Otherwise require explicit flags (CI mode).
			tty := isTerminal(os.Stdin)
			if name == "" && stack == "" && tty && !yes {
				return runInteractive(c.OutOrStdout(), c.ErrOrStderr())
			}

			if name == "" {
				return fmt.Errorf("%w: name is required (positional or interactive)", validate.ErrInvalidName)
			}
			if stack == "" {
				return errMissingStack
			}

			opts := engine.Options{
				ProjectName:    name,
				Stack:          stack,
				Auth:           defaultNone(auth),
				DB:             defaultNone(db),
				CI:             defaultNone(ci),
				Docker:         docker,
				Out:            out,
				Vars:           varsMap,
				DryRun:         dryRun,
				NoHooks:        noHooks,
				Force:          force,
				ForceOverwrite: forceOverwrite,
				Stdout:         c.OutOrStdout(),
				Stderr:         c.ErrOrStderr(),
			}

			return runGenerate(ctx, opts, c.OutOrStdout(), c.ErrOrStderr())
		},
	}

	c.Flags().StringVar(&stack, "stack", "", "stack to scaffold (fastify|gin|spring|...)")
	c.Flags().StringVar(&auth, "auth", "none", "auth variant (jwt|oauth|none)")
	c.Flags().StringVar(&db, "db", "none", "database variant (postgres|mysql|sqlite|none)")
	c.Flags().StringVar(&ci, "ci", "none", "CI variant (github|gitlab|none)")
	c.Flags().BoolVar(&docker, "docker", false, "include Dockerfile + compose")
	c.Flags().StringVarP(&out, "out", "o", "", "destination directory (default ./<name>)")
	c.Flags().BoolVar(&dryRun, "dry-run", false, "print plan and hooks without writing files")
	c.Flags().BoolVar(&noHooks, "no-hooks", false, "skip post_generate hooks")
	c.Flags().BoolVar(&force, "force", false, "allow generating into a non-empty directory")
	c.Flags().BoolVar(&forceOverwrite, "force-overwrite", false, "allow overwriting existing files (use with --force)")
	c.Flags().BoolVar(&yes, "yes", false, "accept all confirmations (non-interactive)")
	c.Flags().StringArrayVar(&vars, "var", nil, "additional placeholders as key=value (repeatable)")

	return c
}

func defaultNone(s string) string {
	if s == "" {
		return "none"
	}
	return s
}

// parseVars parses --var key=value flags. Each value must contain '='.
// Duplicates later override earlier ones (the last one wins).
func parseVars(pairs []string) (map[string]string, error) {
	out := map[string]string{}
	for _, p := range pairs {
		i := strings.Index(p, "=")
		if i < 0 {
			return nil, fmt.Errorf("--var %q: expected key=value", p)
		}
		out[p[:i]] = p[i+1:]
	}
	return out, nil
}

func runGenerate(ctx context.Context, opts engine.Options, stdout, _ io.Writer) error {
	res, err := engine.Run(ctx, templates.FS, opts)
	if err != nil {
		return err
	}
	if opts.DryRun {
		fmt.Fprint(stdout, engine.FormatDryRun(res))
		return nil
	}
	// Print the tree and next steps.
	fmt.Fprintln(stdout, "Generated project tree:")
	fmt.Fprint(stdout, engine.TreeString(res.Plan))
	fmt.Fprintln(stdout)
	if next := hooks.FormatNextSteps(res.Manifest, opts.ProjectName); next != "" {
		// Use the absolute out dir if --out was given, otherwise relative name.
		dir := opts.Out
		if dir == "" {
			dir = opts.ProjectName
		}
		fmt.Fprintln(stdout, hooks.FormatNextSteps(res.Manifest, dir))
	}
	return nil
}

// runInteractive drives the Bubbletea form and then calls runGenerate with
// the collected answers.
func runInteractive(stdout, stderr io.Writer) error {
	answers, err := tui.Run()
	if err != nil {
		return err
	}
	if answers == nil {
		// user cancelled
		return nil
	}
	opts := engine.Options{
		ProjectName: answers.Name,
		Stack:       answers.Stack,
		Auth:        defaultNone(answers.Auth),
		DB:          defaultNone(answers.DB),
		CI:          defaultNone(answers.CI),
		Docker:      answers.Docker,
		Out:         answers.Out,
		DryRun:      false,
		NoHooks:     false,
		Force:       false,
		Stdout:      stdout,
		Stderr:      stderr,
	}
	return runGenerate(context.Background(), opts, stdout, stderr)
}
