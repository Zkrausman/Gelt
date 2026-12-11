# Testing

Supported delivery checks target Linux. The Go module declares Go 1.26.0; CI
uses Go 1.26.12. From the repository root:

```bash
go test ./...
go test -race ./...
go vet ./...
go build ./...
golangci-lint run
govulncheck ./...
```

For V2, install Node.js 22 and run:

```bash
npm --prefix v2 ci --no-audit --no-fund
npm --prefix v2 test
npm --prefix v2 run build
npm --prefix v2 run test:smoke
```

V2 CI also exercises the local options desk with synthetic M29/M30/M31 reports
in a sandboxed browser on desktop and mobile viewports. Passing automated tests
does not establish real provider compatibility, market-data quality,
profitability, or operational readiness. See the repository
[verification instructions](https://github.com/Zkrausman/Gelt/blob/master/AGENTS.md).
