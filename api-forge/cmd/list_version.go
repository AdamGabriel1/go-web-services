package cmd

import (
	"fmt"
	"io"

	"github.com/AdamGabriel1/go-web-services/api-forge/internal/engine"
	"github.com/AdamGabriel1/go-web-services/api-forge/internal/template"
	"github.com/AdamGabriel1/go-web-services/api-forge/templates"
	"github.com/spf13/cobra"
)

func newListCmd() *cobra.Command {
	var (
		stack  string
		asJSON bool
	)
	c := &cobra.Command{
		Use:   "list",
		Short: "List stacks and their features (reads embedded manifests)",
		Long: `Prints every stack embedded in the binary, its display name and the
features and variants it supports. With --json the output is structured for
scripts.`,
		Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			stacks, err := template.ListStacks(templates.FS)
			if err != nil {
				return err
			}
			if stack != "" {
				ok := false
				for _, s := range stacks {
					if s == stack {
						ok = true
						break
					}
				}
				if !ok {
					return fmt.Errorf("stack %q not found", stack)
				}
				stacks = []string{stack}
			}
			out := c.OutOrStdout()
			if asJSON {
				return printJSON(out, stacks)
			}
			return printHuman(out, stacks)
		},
	}
	c.Flags().StringVar(&stack, "stack", "", "filter to a single stack")
	c.Flags().BoolVar(&asJSON, "json", false, "emit JSON for scripts")
	return c
}

func printHuman(w io.Writer, stacks []string) error {
	if len(stacks) == 0 {
		fmt.Fprintln(w, "(no stacks embedded)")
		return nil
	}
	for _, s := range stacks {
		m, err := template.LoadManifest(templates.FS, s)
		if err != nil {
			return err
		}
		fmt.Fprintf(w, "%s — %s\n", m.Name, m.DisplayName)
		for _, f := range m.Features {
			if len(f.Variants) == 0 {
				fmt.Fprintf(w, "  feature: %s (boolean)\n", f.Name)
				continue
			}
			fmt.Fprintf(w, "  feature: %s  variants: %v\n", f.Name, f.Variants)
		}
		if len(m.Validations) > 0 {
			fmt.Fprintf(w, "  validations:\n")
			for _, v := range m.Validations {
				fmt.Fprintf(w, "    - %s: %s\n", v.ID, v.Message)
			}
		}
	}
	return nil
}

// stackJSON is the shape we emit with --json.
type stackJSON struct {
	Name        string           `json:"name"`
	DisplayName string           `json:"display_name"`
	Features    []featureJSON    `json:"features"`
	Validations []validationJSON `json:"validations"`
	Hooks       []hookJSON       `json:"hooks"`
}

type featureJSON struct {
	Name     string   `json:"name"`
	Variants []string `json:"variants,omitempty"`
	Overlay  string   `json:"overlay"`
	Requires []string `json:"requires,omitempty"`
}

type validationJSON struct {
	ID      string `json:"id"`
	Expr    string `json:"expr"`
	Message string `json:"message"`
}

type hookJSON struct {
	Cmd  string `json:"cmd"`
	When string `json:"when"`
}

func printJSON(w io.Writer, stacks []string) error {
	out := make([]stackJSON, 0, len(stacks))
	for _, s := range stacks {
		m, err := template.LoadManifest(templates.FS, s)
		if err != nil {
			return err
		}
		sj := stackJSON{
			Name:        m.Name,
			DisplayName: m.DisplayName,
		}
		for _, f := range m.Features {
			sj.Features = append(sj.Features, featureJSON{
				Name:     f.Name,
				Variants: f.Variants,
				Overlay:  f.Overlay,
				Requires: f.Requires,
			})
		}
		for _, v := range m.Validations {
			sj.Validations = append(sj.Validations, validationJSON{ID: v.ID, Expr: v.Expr, Message: v.Message})
		}
		for _, h := range m.Hooks.PostGenerate {
			sj.Hooks = append(sj.Hooks, hookJSON{Cmd: h.Cmd, When: h.When})
		}
		out = append(out, sj)
	}
	raw, err := jsonMarshal(out)
	if err != nil {
		return err
	}
	fmt.Fprintln(w, string(raw))
	return nil
}

func newVersionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the api-forge version",
		Args:  cobra.NoArgs,
		Run: func(c *cobra.Command, _ []string) {
			fmt.Fprintf(c.OutOrStdout(), "api-forge %s\n", engine.Version)
		},
	}
}
