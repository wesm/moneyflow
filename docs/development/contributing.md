# Contribute to Moneyflow

Report bugs with reproduction steps, the output of `moneyflow version`, and your operating
system. Use synthetic examples; never attach real transactions, provider credentials, profile
databases, or unsanitized screenshots.

## Submit a code change

1. Read [AGENTS.md](https://github.com/wesm/moneyflow/blob/main/AGENTS.md) and the relevant
   owning guide.
2. Set up the Go and web development tools from [Develop Moneyflow](developing.md).
3. Add a focused behavior test, confirm it fails, and implement the change.
4. Run the required verification commands and update the owning documentation.
5. Describe the user-visible result and any remaining limitations in your pull request.

Keep changes scoped. Shared accounting, validation, and provider behavior belong in
`internal/app`, not duplicated across `internal/api`, `web/`, or `internal/mcp`. Documentation
changes follow
[Maintaining the documentation](https://github.com/wesm/moneyflow/blob/main/docs/README.md).
