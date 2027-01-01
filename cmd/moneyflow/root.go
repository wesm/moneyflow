package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/spf13/cobra"
	"github.com/wesm/moneyflow/internal/api"
	"github.com/wesm/moneyflow/internal/app"
	"github.com/wesm/moneyflow/internal/assembly"
	"github.com/wesm/moneyflow/internal/version"
)

type openAPIWriter func(format string) ([]byte, error)

// PromptFunc reads one local prompt value. Secret prompts must disable terminal echo.
type PromptFunc func(context.Context, string, bool) (string, error)

// IOStreams contains command input, output, and the seams that tests replace.
type IOStreams struct {
	In       io.Reader
	Out      io.Writer
	Err      io.Writer
	RunWeb   WebRunner
	BuildWeb WebDependencyBuilder
	RunMCP   MCPRunner
	BuildMCP MCPDependencyBuilder
	// OpenProfile owns persistent and demo SQLite lifecycle at the command boundary.
	OpenProfile ProfileOpener
	// Concrete provider factories and Prompt are lifecycle seams overridden in tests.
	OpenMonarch   assembly.MonarchFactory
	OpenYNAB      assembly.YNABFactory
	OpenSimpleFIN assembly.SimpleFINFactory
	ImportAmazon  AmazonCommandImporter
	Prompt        PromptFunc
	// Listen, OpenBrowser, and SignalContext are production lifecycle seams overridden in tests.
	Listen        ListenerFactory
	OpenBrowser   BrowserOpener
	SignalContext SignalContext
	// OpenAPIWriter overrides deterministic schema generation in command tests.
	OpenAPIWriter openAPIWriter
	// Now supplies command-boundary calendar time for initial date filters.
	Now func() time.Time
}

func newRootCommand(streams IOStreams) *cobra.Command {
	command := &cobra.Command{
		Use:   "moneyflow",
		Short: "Portable personal-finance analysis",
		Example: "  moneyflow web --demo\n" +
			"  moneyflow provider connect monarch --currency USD --scale 2\n" +
			"  moneyflow web --open=false\n" +
			"  moneyflow mcp --profile \"Example Profile\"\n" +
			"  moneyflow version",
		Args:          cobra.NoArgs,
		SilenceErrors: true,
		SilenceUsage:  true,
		RunE: func(command *cobra.Command, _ []string) error {
			return command.Help()
		},
	}
	command.SetIn(streams.In)
	command.SetOut(streams.Out)
	command.SetErr(streams.Err)
	command.AddCommand(&cobra.Command{
		Use:   "version",
		Short: "Print version information",
		Args:  cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			_, err := fmt.Fprintf(
				command.OutOrStdout(),
				"moneyflow %s (commit %s, built %s)\n",
				version.Version,
				version.Commit,
				version.BuildDate,
			)
			return err
		},
	})
	command.AddCommand(newOpenAPICommand(streams))
	command.AddCommand(newWebCommand(streams))
	command.AddCommand(newMCPCommand(streams))
	command.AddCommand(newProviderCommand(streams))
	command.AddCommand(newProfileCommand(streams))
	return command
}

func newOpenAPICommand(streams IOStreams) *cobra.Command {
	var format string
	command := &cobra.Command{
		Use:   "openapi",
		Short: "Write the HTTP API contract",
		Args:  cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			if format != "yaml" && format != "json" {
				return fmt.Errorf("unsupported OpenAPI format %q: use yaml or json", format)
			}
			writer := streams.OpenAPIWriter
			if writer == nil {
				writer = writeOpenAPI
			}
			data, err := writer(format)
			if err != nil {
				return fmt.Errorf("write OpenAPI: %w", err)
			}
			if _, err := command.OutOrStdout().Write(data); err != nil {
				return fmt.Errorf("write OpenAPI output: %w", err)
			}
			return nil
		},
	}
	command.Flags().StringVar(&format, "format", "yaml", "output format: yaml or json")
	return command
}

func writeOpenAPI(format string) ([]byte, error) {
	opened, err := openTemporaryContractProfile(context.Background())
	if err != nil {
		return nil, err
	}
	server, err := api.New(api.Config{
		Resolver: contractProfileResolver{
			service: opened.Service, root: opened.Paths.Root, temporary: true,
		},
		BasePath: "/", Version: version.Version,
	})
	if err != nil {
		return nil, errors.Join(fmt.Errorf("build API contract: %w", err), opened.Close())
	}
	var data []byte
	if format == "json" {
		data, err = server.OpenAPIJSON()
	} else {
		data, err = server.OpenAPIYAML()
	}
	return data, errors.Join(err, opened.Close())
}

type contractProfileResolver struct {
	service   *app.Service
	root      string
	temporary bool
}

func (resolver contractProfileResolver) Acquire(context.Context, string) (api.ProfileLease, error) {
	return resolver, nil
}

func (resolver contractProfileResolver) Service() *app.Service { return resolver.service }
func (resolver contractProfileResolver) ProfileRoot() string   { return resolver.root }
func (resolver contractProfileResolver) Temporary() bool       { return resolver.temporary }
func (contractProfileResolver) Release() error                 { return nil }
