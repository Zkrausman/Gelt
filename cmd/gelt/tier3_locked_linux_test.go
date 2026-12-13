//go:build linux

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

const (
	tier3LockedChildFlag = "GELT_TEST_TIER3_LOCKED_CHILD"
)

func TestTier3LockedCLI(t *testing.T) {
	var networkAttempts atomic.Int64
	decoyServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		networkAttempts.Add(1)
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer decoyServer.Close()
	proxyServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		networkAttempts.Add(1)
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer proxyServer.Close()

	type scenario struct {
		name    string
		command string
		config  string
	}
	cases := []scenario{
		{name: "absent-config", command: "buy", config: "absent"},
		{name: "decoy-config", command: "sell", config: "decoy"},
		{name: "app-config-read-tripwire", command: "buy", config: "config-fifo"},
		{name: "mcp-config-read-tripwire", command: "sell", config: "mcp-fifo"},
	}
	for _, testCase := range cases {
		testCase := testCase
		t.Run("T01_"+testCase.command+"/"+testCase.name, func(t *testing.T) {
			home := t.TempDir()
			geltDir := filepath.Join(home, ".gelt")
			configPath := filepath.Join(geltDir, "config.json")
			mcpPath := filepath.Join(geltDir, "mcp.json")
			var expectedPaths []string
			var originalConfig, originalMCP []byte

			switch testCase.config {
			case "absent":
			case "decoy":
				if err := os.MkdirAll(geltDir, 0700); err != nil {
					t.Fatal("could not create isolated config directory")
				}
				originalConfig = []byte("{}\n")
				mcpConfig := map[string]string{
					"server_url": decoyServer.URL,
					"account_id": "synthetic-account",
				}
				var err error
				originalMCP, err = json.Marshal(mcpConfig)
				if err != nil {
					t.Fatal("could not encode synthetic decoy config")
				}
				for path, content := range map[string][]byte{configPath: originalConfig, mcpPath: originalMCP} {
					if err := os.WriteFile(path, content, 0600); err != nil {
						t.Fatal("could not write isolated synthetic config")
					}
				}
				expectedPaths = []string{".gelt", ".gelt/config.json", ".gelt/mcp.json"}
			case "config-fifo":
				if err := os.MkdirAll(geltDir, 0700); err != nil {
					t.Fatal("could not create isolated config directory")
				}
				if err := syscall.Mkfifo(configPath, 0600); err != nil {
					t.Fatal("could not create isolated app-config read tripwire")
				}
				expectedPaths = []string{".gelt", ".gelt/config.json"}
			case "mcp-fifo":
				if err := os.MkdirAll(geltDir, 0700); err != nil {
					t.Fatal("could not create isolated config directory")
				}
				originalConfig = []byte("{}\n")
				if err := os.WriteFile(configPath, originalConfig, 0600); err != nil {
					t.Fatal("could not write isolated synthetic app config")
				}
				if err := syscall.Mkfifo(mcpPath, 0600); err != nil {
					t.Fatal("could not create isolated MCP-config read tripwire")
				}
				expectedPaths = []string{".gelt", ".gelt/config.json", ".gelt/mcp.json"}
			default:
				t.Fatalf("unknown synthetic config case %q", testCase.config)
			}

			before := networkAttempts.Load()
			code, stdout, stderr, timedOut := runTier3LockedCLIChild(t, home, proxyServer.URL, testCase.command)
			if timedOut {
				t.Fatal("locked command exceeded its deadline; isolated config or network tripwire fired")
			}
			if code != 1 || stdout != "" || stderr != "tier3_locked\n" {
				t.Fatalf("locked CLI contract mismatch: exit=%d stdout_bytes=%d fixed_stderr=%t", code, len(stdout), stderr == "tier3_locked\n")
			}
			if got := networkAttempts.Load(); got != before {
				t.Fatalf("locked command attempted %d fake network requests", got-before)
			}
			requireTier3LockedHomeFiles(t, home, expectedPaths)
			if testCase.config == "decoy" {
				requireTier3LockedFileBytes(t, configPath, originalConfig)
				requireTier3LockedFileBytes(t, mcpPath, originalMCP)
			}
			if testCase.config == "config-fifo" {
				requireTier3LockedFIFO(t, configPath)
			}
			if testCase.config == "mcp-fifo" {
				requireTier3LockedFileBytes(t, configPath, originalConfig)
				requireTier3LockedFIFO(t, mcpPath)
			}
		})
	}
	t.Run("T01_argument_shapes", func(t *testing.T) {
		for _, args := range [][]string{
			nil,
			{"SYNTHETIC"},
			{"SYNTHETIC", "10.00"},
			{"SYNTHETIC", "not-a-number"},
		} {
			var diagnostic bytes.Buffer
			if code := tier3LockedOrderDenial(args, &diagnostic); code != 1 || diagnostic.String() != "tier3_locked\n" {
				t.Fatal("legacy command input shape changed the fixed denial")
			}
		}
	})

	t.Run("T04_locked_help", func(t *testing.T) {
		help := globalHelp(Version)
		for _, command := range []string{"buy", "sell"} {
			found := false
			for _, line := range strings.Split(help, "\n") {
				if strings.HasPrefix(strings.TrimSpace(line), command+" <SYMBOL>") {
					found = true
					if !strings.Contains(line, "Disabled: Tier 3 order path is locked (tier3_locked)") {
						t.Fatalf("global help describes %s as executable", command)
					}
				}
			}
			if !found {
				t.Fatalf("global help omits the %s command entry", command)
			}
		}
	})
	t.Run("T04_production_order_call_graph", requireTier3LockedProductionGraph)
}

func TestTier3LockedCLIBuyChild(t *testing.T) {
	if os.Getenv(tier3LockedChildFlag) != "run-fixed-synthetic-v1" {
		return
	}
	os.Args = []string{"gelt", "buy", "SYNTHETIC", "10.00"}
	main()
}

func TestTier3LockedCLISellChild(t *testing.T) {
	if os.Getenv(tier3LockedChildFlag) != "run-fixed-synthetic-v1" {
		return
	}
	os.Args = []string{"gelt", "sell", "SYNTHETIC", "10.00"}
	main()
}

func runTier3LockedCLIChild(t *testing.T, home, proxyURL, command string) (int, string, string, bool) {
	t.Helper()

	helperTest := ""
	switch command {
	case "buy":
		helperTest = "TestTier3LockedCLIBuyChild"
	case "sell":
		helperTest = "TestTier3LockedCLISellChild"
	default:
		t.Fatal("child command is outside the fixed synthetic scenarios")
	}
	executable, err := filepath.Abs(os.Args[0])
	if err != nil {
		t.Fatal("could not resolve the isolated test executable")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// #nosec G204 -- executable is this test binary and helperTest is selected from two fixed synthetic helpers above.
	cmd := exec.CommandContext(ctx, executable, "-test.run=^"+helperTest+"$")
	cmd.Dir = home
	cmd.Env = []string{
		"HOME=" + home,
		"USERPROFILE=" + home,
		"TMPDIR=" + home,
		"GOMAXPROCS=2",
		"PATH=" + os.Getenv("PATH"),
		"HTTP_PROXY=" + proxyURL,
		"HTTPS_PROXY=" + proxyURL,
		"http_proxy=" + proxyURL,
		"https_proxy=" + proxyURL,
		"NO_PROXY=",
		"no_proxy=",
		"ALL_PROXY=" + proxyURL,
		"GELT_TIER3_UNLOCK=1",
		"GELT_ENABLE_LIVE_ORDERS=true",
		"ROBINHOOD_MCP_ALLOW_ORDERS=true",
		"ROBINHOOD_MCP_SANDBOX=false",
		tier3LockedChildFlag + "=run-fixed-synthetic-v1",
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err = cmd.Run()
	if ctx.Err() != nil {
		return -1, stdout.String(), stderr.String(), true
	}
	if err == nil {
		return 0, stdout.String(), stderr.String(), false
	}
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		t.Fatal("isolated CLI child could not be started")
	}
	return exitErr.ExitCode(), stdout.String(), stderr.String(), false
}

func requireTier3LockedHomeFiles(t *testing.T, home string, expected []string) {
	t.Helper()
	var actual []string
	err := filepath.WalkDir(home, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == home {
			return nil
		}
		relative, err := filepath.Rel(home, path)
		if err != nil {
			return err
		}
		actual = append(actual, filepath.ToSlash(relative))
		return nil
	})
	if err != nil {
		t.Fatal("could not inspect isolated CLI home")
	}
	sort.Strings(actual)
	sort.Strings(expected)
	if len(actual) != len(expected) {
		t.Fatalf("locked command changed isolated home contents: got %d entries, want %d", len(actual), len(expected))
	}
	for i := range actual {
		if actual[i] != expected[i] {
			t.Fatalf("locked command changed isolated home contents at entry %d", i)
		}
	}
}

func requireTier3LockedFileBytes(t *testing.T, path string, expected []byte) {
	t.Helper()
	// #nosec G304 -- callers pass only fixed fixture names under this test's t.TempDir.
	actual, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(actual, expected) {
		t.Fatal("locked command read or changed the synthetic config fixture")
	}
}

func requireTier3LockedFIFO(t *testing.T, path string) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil || info.Mode()&os.ModeNamedPipe == 0 {
		t.Fatal("config-read tripwire changed during locked dispatch")
	}
}

func requireTier3LockedProductionGraph(t *testing.T) {
	t.Helper()
	workingDirectory, err := os.Getwd()
	if err != nil {
		t.Fatal("could not locate the fixed production-source audit roots")
	}
	repoRoot := filepath.Clean(filepath.Join(workingDirectory, "../.."))
	requireTier3LockedCommandClause(t, filepath.Join(repoRoot, "cmd", "gelt", "main.go"))
	requireTier3LockedOrderAPIBodies(t, filepath.Join(repoRoot, "pkg", "robinhood", "mcp.go"))

	var violations []string
	for _, sourceRoot := range []string{"cmd", "pkg", "internal"} {
		root := filepath.Join(repoRoot, sourceRoot)
		if _, err := os.Stat(root); errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			t.Fatal("could not inspect fixed production-source audit root")
		}
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() {
				if entry.Name() == "vendor" || entry.Name() == ".worktrees" {
					return filepath.SkipDir
				}
				return nil
			}
			if filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			files := token.NewFileSet()
			source, err := parser.ParseFile(files, path, nil, 0)
			if err != nil {
				return err
			}
			ast.Inspect(source, func(node ast.Node) bool {
				switch value := node.(type) {
				case *ast.CallExpr:
					name := ""
					switch function := value.Fun.(type) {
					case *ast.Ident:
						name = function.Name
					case *ast.SelectorExpr:
						name = function.Sel.Name
					}
					if name == "ExecuteMCPOrder" || name == "executeMCPOrderInternal" {
						position := files.Position(value.Pos())
						relative, _ := filepath.Rel(repoRoot, path)
						violations = append(violations, relative+":"+strconv.Itoa(position.Line)+": order dispatcher call")
					}
				case *ast.BasicLit:
					if value.Kind == token.STRING {
						literal, err := strconv.Unquote(value.Value)
						if err == nil && literal == "place_equity_order" {
							position := files.Position(value.Pos())
							relative, _ := filepath.Rel(repoRoot, path)
							violations = append(violations, relative+":"+strconv.Itoa(position.Line)+": legacy order operation literal")
						}
					}
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatal("could not parse fixed production-source audit roots")
		}
	}
	if len(violations) != 0 {
		t.Fatalf("production source retains a legacy order path: %s", strings.Join(violations, "; "))
	}
}

func requireTier3LockedCommandClause(t *testing.T, path string) {
	t.Helper()
	files := token.NewFileSet()
	source, err := parser.ParseFile(files, path, nil, 0)
	if err != nil {
		t.Fatal("could not parse the fixed CLI dispatch source")
	}
	found := false
	valid := false
	ast.Inspect(source, func(node ast.Node) bool {
		switchStatement, ok := node.(*ast.SwitchStmt)
		if !ok {
			return true
		}
		if tag, ok := switchStatement.Tag.(*ast.Ident); !ok || tag.Name != "command" {
			return true
		}
		for _, statement := range switchStatement.Body.List {
			clause, ok := statement.(*ast.CaseClause)
			if !ok || len(clause.List) != 2 || !tier3LockedCaseLabels(clause.List) {
				continue
			}
			found = true
			if len(clause.Body) == 1 && tier3LockedExitOne(clause.Body[0]) {
				valid = true
			}
		}
		return true
	})
	if !found || !valid {
		t.Fatal("buy/sell dispatch must only print tier3_locked and exit 1")
	}
	requireTier3LockedDiagnosticBody(t, source)
}

func tier3LockedCaseLabels(labels []ast.Expr) bool {
	want := map[string]bool{"buy": false, "sell": false}
	for _, label := range labels {
		literal, ok := label.(*ast.BasicLit)
		if !ok || literal.Kind != token.STRING {
			return false
		}
		value, err := strconv.Unquote(literal.Value)
		if err != nil {
			return false
		}
		if _, ok := want[value]; !ok {
			return false
		}
		want[value] = true
	}
	return want["buy"] && want["sell"]
}

func tier3LockedFprintln(statement ast.Stmt) bool {
	expression, ok := statement.(*ast.ExprStmt)
	if !ok {
		return false
	}
	call, ok := expression.X.(*ast.CallExpr)
	if !ok || len(call.Args) != 2 {
		return false
	}
	function, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || function.Sel.Name != "Fprintln" {
		return false
	}
	packageName, ok := function.X.(*ast.Ident)
	if !ok || packageName.Name != "fmt" {
		return false
	}
	writer, ok := call.Args[0].(*ast.Ident)
	return ok && writer.Name == "stderr" && tier3LockedSelector(call.Args[1], "robinhood", "ErrTier3Locked")
}

func tier3LockedExitOne(statement ast.Stmt) bool {
	expression, ok := statement.(*ast.ExprStmt)
	if !ok {
		return false
	}
	exitCall, ok := expression.X.(*ast.CallExpr)
	if !ok || len(exitCall.Args) != 1 || !tier3LockedSelector(exitCall.Fun, "os", "Exit") {
		return false
	}
	denialCall, ok := exitCall.Args[0].(*ast.CallExpr)
	if !ok || len(denialCall.Args) != 2 {
		return false
	}
	function, ok := denialCall.Fun.(*ast.Ident)
	if !ok || function.Name != "tier3LockedOrderDenial" {
		return false
	}
	arguments, ok := denialCall.Args[0].(*ast.SliceExpr)
	if !ok || arguments.High != nil || arguments.Max != nil || !tier3LockedSelector(arguments.X, "os", "Args") {
		return false
	}
	start, ok := arguments.Low.(*ast.BasicLit)
	if !ok || start.Kind != token.INT || start.Value != "2" {
		return false
	}
	return tier3LockedSelector(denialCall.Args[1], "os", "Stderr")
}

func requireTier3LockedDiagnosticBody(t *testing.T, source *ast.File) {
	t.Helper()
	found := false
	valid := false
	for _, declaration := range source.Decls {
		function, ok := declaration.(*ast.FuncDecl)
		if !ok || function.Name.Name != "tier3LockedOrderDenial" {
			continue
		}
		found = true
		if function.Body == nil || len(function.Body.List) != 2 || !tier3LockedFprintln(function.Body.List[0]) {
			continue
		}
		statement, ok := function.Body.List[1].(*ast.ReturnStmt)
		if !ok || len(statement.Results) != 1 {
			continue
		}
		code, ok := statement.Results[0].(*ast.BasicLit)
		valid = ok && code.Kind == token.INT && code.Value == "1"
	}
	if !found || !valid {
		t.Fatal("Tier 3 denial helper must only print tier3_locked and return 1")
	}
}

func tier3LockedSelector(expression ast.Expr, packageName, selectorName string) bool {
	selector, ok := expression.(*ast.SelectorExpr)
	if !ok || selector.Sel.Name != selectorName {
		return false
	}
	packageIdent, ok := selector.X.(*ast.Ident)
	return ok && packageIdent.Name == packageName
}

func requireTier3LockedOrderAPIBodies(t *testing.T, path string) {
	t.Helper()
	source, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
	if err != nil {
		t.Fatal("could not parse the fixed legacy order API source")
	}
	remaining := map[string]bool{
		"ExecuteMCPOrder":         false,
		"executeMCPOrderInternal": false,
	}
	valid := true
	for _, declaration := range source.Decls {
		function, ok := declaration.(*ast.FuncDecl)
		if !ok {
			continue
		}
		if _, ok := remaining[function.Name.Name]; !ok {
			continue
		}
		remaining[function.Name.Name] = true
		if function.Body == nil || len(function.Body.List) != 1 {
			valid = false
			continue
		}
		statement, ok := function.Body.List[0].(*ast.ReturnStmt)
		if !ok || len(statement.Results) != 2 || !tier3LockedIdent(statement.Results[0], "nil") || !tier3LockedIdent(statement.Results[1], "ErrTier3Locked") {
			valid = false
		}
	}
	if !valid || !remaining["ExecuteMCPOrder"] || !remaining["executeMCPOrderInternal"] {
		t.Fatal("legacy exported and private order APIs must unconditionally return ErrTier3Locked")
	}
}

func tier3LockedIdent(expression ast.Expr, name string) bool {
	ident, ok := expression.(*ast.Ident)
	return ok && ident.Name == name
}
