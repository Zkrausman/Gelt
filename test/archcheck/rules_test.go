package archcheck

import (
	"go/ast"
	"go/token"
	"go/types"
	"maps"
	"path"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Resolve repository symbols without loading external dependencies. The
// ordinary build gates check compilation. Missing external signatures are
// supplemented by explicit syntax checks, never by running a product binary.
type resolver struct {
	files map[string][]*ast.File
	pkgs  map[string]*types.Package
	pos   *token.FileSet
	info  types.Info
}

func (r *resolver) Import(p string) (*types.Package, error) {
	if pkg := r.pkgs[p]; pkg != nil {
		return pkg, nil
	}
	files := r.files[p]
	name := path.Base(p)
	if len(files) > 0 {
		name = files[0].Name.Name
	}
	pkg := types.NewPackage(p, name)
	r.pkgs[p] = pkg
	if len(files) == 0 {
		pkg.MarkComplete()
		return pkg, nil
	}
	conf := types.Config{Importer: r, Error: func(error) {}, DisableUnusedImportCheck: true}
	_ = types.NewChecker(&conf, r.pos, pkg, &r.info).Files(files)
	return pkg, nil
}
func resolve(g *tree) *types.Info {
	r := resolver{map[string][]*ast.File{}, map[string]*types.Package{}, g.pos, types.Info{
		Types: make(map[ast.Expr]types.TypeAndValue, len(g.files)*440), Defs: make(map[*ast.Ident]types.Object, len(g.files)*60), Uses: make(map[*ast.Ident]types.Object, len(g.files)*270),
	}}
	for _, name := range slices.Sorted(maps.Keys(g.files)) {
		p := "gelt/" + path.Dir(name)
		f := g.files[name]
		if f.Name.Name == "main" && !roots[p] {
			p += "/standalone"
		}
		r.files[p] = append(r.files[p], f)
	}
	for _, p := range slices.Sorted(maps.Keys(r.files)) {
		_, _ = r.Import(p)
	}
	return &r.info
}

type finding struct {
	rule, file, scope, detail, source string
	line                              int
}

func (f finding) key() string {
	return strings.Join([]string{f.rule, f.file, f.scope, f.detail, f.source}, "\x00")
}

type scan struct {
	*tree
	*types.Info
	hits        []finding
	name, scope string
	imports     map[string]string
	taint       map[types.Object]bool
	decl        ast.Decl
	fields      map[*ast.Field]bool
	raw         map[types.Object]bool
	scales      map[types.Object]string
}

func (s *scan) text(n ast.Node) string {
	if n == nil {
		return ""
	}
	f := s.pos.File(n.Pos())
	return string(s.src[s.name][f.Offset(n.Pos()):f.Offset(n.End())])
}
func (s *scan) hit(rule string, n ast.Node, detail string) {
	s.hits = append(s.hits, finding{rule, s.name, s.scope, detail, s.text(n), s.pos.Position(n.Pos()).Line})
}
func id(e ast.Expr) string {
	switch v := e.(type) {
	case *ast.Ident:
		return v.Name
	case *ast.SelectorExpr:
		return v.Sel.Name
	case *ast.StarExpr:
		return id(v.X)
	case *ast.ParenExpr:
		return id(v.X)
	}
	return ""
}
func (s *scan) sym(e ast.Expr) string {
	if x, ok := e.(*ast.SelectorExpr); ok {
		if p := s.imports[id(x.X)]; p != "" {
			return p + "." + x.Sel.Name
		}
	}
	if i, ok := e.(*ast.Ident); ok {
		if obj := s.ObjectOf(i); obj != nil && obj.Pkg() != nil {
			return obj.Pkg().Path() + "." + obj.Name()
		}
	}
	return id(e)
}
func named(t types.Type) string {
	if t == nil {
		return ""
	}
	t = types.Unalias(t)
	if p, ok := t.(*types.Pointer); ok {
		return named(p.Elem())
	}
	if n, ok := t.(*types.Named); ok && n.Obj().Pkg() != nil {
		return n.Obj().Pkg().Path() + "." + n.Obj().Name()
	}
	return ""
}
func floating(t types.Type) bool {
	if t == nil {
		return false
	}
	b, ok := t.Underlying().(*types.Basic)
	return ok && b.Info()&types.IsFloat != 0
}
func exact(name string) bool {
	switch name {
	case "pkg/risk/governor.go", "pkg/shadow/shadow.go", "pkg/shadow/paper_runner.go", "pkg/shadow/recorded_status.go":
		return true
	}
	if strings.HasPrefix(name, "pkg/store/fleet") && path.Dir(name) == "pkg/store" {
		return true
	}
	for _, p := range []string{"internal/btc/", "internal/market/", "internal/money/", "internal/books/", "internal/brk150/", "internal/execsim/", "internal/lifecycle/", "internal/shadowfleet/", "cmd/gelt-btc-paper/", "pkg/broker/"} {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}
func (s *scan) permit(n ast.Node) bool {
	switch s.name + "." + s.scope {
	case "internal/money/decimal.go.Ratio":
		return s.text(n) == "v"
	case "internal/money/decimal.go.Decimal.Float64":
		return s.text(n) == "float64" || s.text(n) == "v" || s.text(n) == "d.rat().Float64()"
	case "internal/money/decimal.go.Decimal.Format":
		return s.text(n) == "d.Float64()"
	case "internal/books/books_linux.go.matches":
		return s.text(n) == "x"
	case "internal/books/metrics_linux.go.State.observe":
		return s.text(n) == "float64(net)" || s.text(n) == "float64(a.Policy.Capital)" || s.text(n) == "float64(net) / 1e6" || s.text(n) == "float64(a.Policy.Capital)/1e6"
	}
	return false
}
func (s *scan) m1(n ast.Node) {
	switch x := n.(type) {
	case *ast.Ident:
		if x.Name == "_" {
			return
		}
		if v, ok := s.Defs[x].(*types.Var); ok && floating(v.Type()) && !s.permit(x) {
			s.hit("M1", x, "float declaration")
		}
		if (x.Name == "WireDecimal" || s.Defs[x] != nil && named(s.Defs[x].Type()) == "gelt/internal/money.WireDecimal") && s.name != "internal/money/wire_decimal.go" {
			s.hit("M1", x, "display value in exact scope")
		}
	case *ast.CallExpr:
		if (floating(s.TypeOf(x)) || id(x.Fun) == "Float64" || s.sym(x.Fun) == "strconv.ParseFloat") && !s.permit(x) {
			s.hit("M1", x, "float call")
		}
	case *ast.BinaryExpr:
		if floating(s.TypeOf(x)) && !s.permit(x) {
			s.hit("M1", x, "float arithmetic")
		}
	case *ast.Field:
		if len(x.Names) == 0 && floating(s.TypeOf(x.Type)) && !s.permit(x) {
			s.hit("M1", x, "unnamed float")
		}
	}
}

func (s *scan) fromFloat(e ast.Expr) bool {
	if e == nil {
		return false
	}
	if floating(s.TypeOf(e)) {
		return true
	}
	switch x := e.(type) {
	case *ast.Ident:
		return s.taint[s.ObjectOf(x)]
	case *ast.SelectorExpr:
		return s.taint[s.ObjectOf(x.Sel)]
	case *ast.BasicLit:
		return s.TypeOf(x) == nil && x.Kind == token.FLOAT
	case *ast.ParenExpr:
		return s.fromFloat(x.X)
	case *ast.UnaryExpr:
		return s.fromFloat(x.X)
	case *ast.BinaryExpr:
		return s.fromFloat(x.X) || s.fromFloat(x.Y)
	case *ast.CallExpr:
		if id(x.Fun) == "Float64" || s.sym(x.Fun) == "strconv.ParseFloat" || s.sym(x.Fun) == "gelt/internal/money.Ratio" {
			return true
		}
		for _, a := range x.Args {
			if s.fromFloat(a) {
				return true
			}
		}
	}
	return false
}
func sink(p, field string) bool {
	switch p {
	case "gelt/pkg/store.TradeRecord", "gelt/pkg/config.SlippageConfig", "gelt/pkg/config.RiskConfig":
		return true
	case "gelt/pkg/config.AppConfig":
		return field == "TotalCapitalUSD"
	}
	return false
}
func (s *scan) statsRatio(n ast.Node) bool {
	return s.name == "internal/money/decimal.go" && s.scope == "Ratio" && s.text(n) == `Parse(strconv.FormatFloat(v, 'g', -1, 64))`
}
func (s *scan) target(lhs ast.Expr, rhs ast.Expr) {
	if s.statsRatio(rhs) {
		return
	}
	if !s.fromFloat(rhs) {
		return
	}
	var obj types.Object
	switch v := lhs.(type) {
	case *ast.Ident:
		obj = s.ObjectOf(v)
	case *ast.SelectorExpr:
		if sink(named(s.TypeOf(v.X)), v.Sel.Name) {
			s.hit("M2", rhs, "float field write")
		}
		obj = s.ObjectOf(v.Sel)
	}
	if obj != nil {
		s.taint[obj] = true
	}
	if named(s.TypeOf(lhs)) == "gelt/internal/money.Decimal" {
		s.hit("M2", rhs, "float to exact")
	}
}
func (s *scan) m2(n ast.Node, risk bool) {
	switch x := n.(type) {
	case *ast.ReturnStmt:
		for _, v := range x.Results {
			if named(s.TypeOf(v)) == "gelt/internal/money.Decimal" && s.fromFloat(v) {
				s.hit("M2", v, "float-derived exact return")
			}
		}
	case *ast.AssignStmt:
		for i, v := range x.Rhs {
			if i < len(x.Lhs) {
				s.target(x.Lhs[i], v)
			}
		}
	case *ast.ValueSpec:
		for i, v := range x.Values {
			if i < len(x.Names) {
				s.target(x.Names[i], v)
			}
		}
	case *ast.CompositeLit:
		typ := s.TypeOf(x)
		if typ == nil {
			return
		}
		st, ok := typ.Underlying().(*types.Struct)
		if !ok {
			return
		}
		for i, v := range x.Elts {
			j := i
			if kv, ok := v.(*ast.KeyValueExpr); ok {
				j = -1
				for k := range st.NumFields() {
					if st.Field(k).Name() == id(kv.Key) {
						j = k
						break
					}
				}
				v = kv.Value
			}
			if j < 0 || j >= st.NumFields() {
				continue
			}
			f := st.Field(j)
			if (sink(named(typ), f.Name()) || named(f.Type()) == "gelt/internal/money.Decimal") && s.fromFloat(v) {
				s.hit("M2", v, "float into "+named(typ)+"."+f.Name())
			}
		}
	case *ast.CallExpr:
		if (s.sym(x.Fun) == "gelt/internal/money.Parse" || s.sym(x.Fun) == "gelt/internal/money.MustParse") && len(x.Args) > 0 && s.fromFloat(x.Args[0]) && !s.statsRatio(x) {
			s.hit("M2", x, "float text into exact parser")
		}
		sig, ok := s.TypeOf(x.Fun).(*types.Signature)
		if !ok {
			return
		}
		for i, a := range x.Args {
			if i < sig.Params().Len() && named(sig.Params().At(i).Type()) == "gelt/internal/money.Decimal" && s.fromFloat(a) {
				s.hit("M2", a, "float argument to "+s.sym(x.Fun))
			}
		}
	case *ast.BinaryExpr:
		if risk && (x.Op == token.EQL || x.Op == token.NEQ || x.Op == token.LSS || x.Op == token.LEQ || x.Op == token.GTR || x.Op == token.GEQ) && (s.fromFloat(x.X) || s.fromFloat(x.Y)) {
			s.hit("M2", x, "float risk decision")
		}
	case *ast.SelectorExpr:
		if s.name == "internal/books/metrics_linux.go" && s.scope == "Metrics.match" && x.Sel.Name == "Close" && named(s.TypeOf(x.X)) == "gelt/internal/books.Decision" {
			s.hit("M2", x, "books.Decision.Close -> Metrics.match slippage")
		}
	}
}

func moneyScale(name string) int {
	switch strings.ToLower(strings.ReplaceAll(name, "_", "")) {
	case "quantity", "qty", "btc", "qtybtc", "btcqty", "quantitybtc":
		return 9
	case "amount", "amountusd", "equity", "equityusd", "balance", "balanceusd", "totalpnlusd", "realizedpnl", "unrealizedpnl", "pnl", "pnlusd", "fee", "feeusd", "fees", "cash", "price", "priceusd", "avgwin", "avgloss", "maxdrawdown", "dailycap":
		return 2
	}
	return 0
}
func unsafeWire(typ types.Type) bool {
	return exposesExact(typ, map[types.Type]bool{})
}
func exposesExact(typ types.Type, seen map[types.Type]bool) bool {
	if typ == nil || seen[typ] {
		return false
	}
	seen[typ] = true
	switch named(typ) {
	case "gelt/internal/money.Decimal", "math/big.Rat":
		return true
	case "gelt/internal/money.WireDecimal":
		return false
	}
	switch x := typ.Underlying().(type) {
	case *types.Array:
		return exposesExact(x.Elem(), seen)
	case *types.Slice:
		return exposesExact(x.Elem(), seen)
	case *types.Map:
		return exposesExact(x.Elem(), seen)
	case *types.Pointer:
		return exposesExact(x.Elem(), seen)
	case *types.Struct:
		for i := range x.NumFields() {
			field := x.Field(i)
			tag, _, _ := strings.Cut(reflect.StructTag(x.Tag(i)).Get("json"), ",")
			if tag != "-" && (field.Exported() || field.Embedded()) && exposesExact(field.Type(), seen) {
				return true
			}
		}
	}
	return false
}
func (s *scan) wire(n ast.Node) {
	boundary := strings.HasPrefix(s.name, "internal/alerts/") || strings.HasPrefix(s.name, "internal/audit/") || strings.HasPrefix(s.name, "pkg/server/") || strings.HasPrefix(s.name, "pkg/notify/")
	switch x := n.(type) {
	case *ast.StructType:
		for _, f := range x.Fields.List {
			s.fields[f] = true
		}
	case *ast.Field:
		if !s.fields[x] {
			return
		}
		var tag string
		if x.Tag != nil {
			raw, _ := strconv.Unquote(x.Tag.Value)
			tag, _, _ = strings.Cut(reflect.StructTag(raw).Get("json"), ",")
		}
		if tag == "-" {
			return
		}
		for _, f := range x.Names {
			if (s.name == "pkg/shadow/shadow.go" && s.scope == "PlanPerformance" || s.name == "pkg/thesis/thesis.go" && s.scope == "ShadowTelemetryRecord") && (f.Name == "AvgWin" || f.Name == "AvgLoss" || f.Name == "MaxDrawdown") && named(s.TypeOf(x.Type)) != "gelt/internal/money.WireDecimal" {
				s.hit("W", x, "#328 "+f.Name)
			}
			if !boundary || !f.IsExported() {
				continue
			}
			if s.name == "pkg/server/server.go" && s.scope == "TelemetryServer.handleShadow" && f.Name == "TotalPnLUSD" && s.text(x) == "TotalPnLUSD float64 `json:\"total_pnl_usd\"`" {
				continue
			}
			if (moneyScale(f.Name) > 0 || moneyScale(tag) > 0) && named(s.TypeOf(x.Type)) != "gelt/internal/money.WireDecimal" {
				detail := "unchecked monetary field"
				if s.name == "pkg/server/leaderboard.go" && s.scope == "benchmarkRow" && f.Name == "Drawdown" {
					detail = "#328 max_drawdown"
				}
				s.hit("W", x, detail)
			} else if s.name == "pkg/server/leaderboard.go" && s.scope == "benchmarkRow" && f.Name == "Drawdown" && id(x.Type) == "benchmarkMetric" {
				s.hit("W", x, "#328 max_drawdown")
			}
		}
		if boundary && (unsafeWire(s.TypeOf(x.Type)) || id(x.Type) == "Decimal") {
			s.hit("W", x, "exact field on wire")
		}
	case *ast.KeyValueExpr:
		if !boundary {
			return
		}
		key := id(x.Key)
		if lit, ok := x.Key.(*ast.BasicLit); ok {
			key, _ = strconv.Unquote(lit.Value)
		}
		if s.name == "pkg/server/server.go" && s.scope == "TelemetryServer.handleShadow" && key == "TotalPnLUSD" && s.text(x.Value) == "perf[i].TotalPnLUSD.Float64()" {
			return
		}
		if s.badAmount(key, x.Value) {
			detail := "unchecked monetary key " + key
			if s.scope == "TelemetryServer.handleRisk" && (key == "qty" || key == "unrealized_pnl") {
				detail = "#328 " + key
			}
			s.hit("W", x, detail)
		} else if unsafeWire(s.TypeOf(x.Value)) || s.rational(x.Value) {
			s.hit("W", x, "exact value on wire")
		}
	case *ast.CallExpr:
		if !boundary {
			return
		}
		switch id(x.Fun) {
		case "Encode", "Marshal", "Execute", "ExecuteTemplate", "Write", "Send":
			for _, a := range x.Args {
				if unsafeWire(s.TypeOf(a)) || id(a) == "Decimal" || s.rational(a) {
					s.hit("W", a, "direct exact export")
				}
				if c, ok := a.(*ast.CallExpr); ok && (id(c.Fun) == "RatString" || id(c.Fun) == "String" || id(c.Fun) == "Float64") {
					s.hit("W", a, "unchecked wire call")
				}
			}
		}
	case *ast.AssignStmt:
		if boundary {
			for i, l := range x.Lhs {
				idx, ok := l.(*ast.IndexExpr)
				if !ok || i >= len(x.Rhs) {
					continue
				}
				lit, ok := idx.Index.(*ast.BasicLit)
				if !ok {
					continue
				}
				key, _ := strconv.Unquote(lit.Value)
				v := x.Rhs[i]
				if unsafeWire(s.TypeOf(v)) || s.rational(v) || s.badAmount(key, v) {
					s.hit("W", x, "unchecked map write "+key)
				}
			}
			s.conversion(x, x.Lhs, x.Rhs)
		}
	case *ast.ValueSpec:
		if boundary {
			var lhs []ast.Expr
			for _, v := range x.Names {
				lhs = append(lhs, v)
			}
			s.conversion(x, lhs, x.Values)
		}
	}
}

var fraction = regexp.MustCompile("^-?[0-9]+/[1-9][0-9]*$")

func (s *scan) ref(e ast.Expr) types.Object {
	switch v := e.(type) {
	case *ast.Ident:
		return s.ObjectOf(v)
	case *ast.SelectorExpr:
		return s.ObjectOf(v.Sel)
	}
	return nil
}
func (s *scan) badAmount(key string, v ast.Expr) bool {
	scale := moneyScale(key)
	if scale == 0 {
		return false
	}
	got, known := s.scales[s.ref(v)]
	return named(s.TypeOf(v)) != "gelt/internal/money.WireDecimal" || known && got != strconv.Itoa(scale)
}
func (s *scan) rational(a ast.Expr) bool {
	if s.raw[s.ref(a)] {
		return true
	}
	if b, ok := a.(*ast.BinaryExpr); ok {
		return s.rational(b.X) || s.rational(b.Y)
	}

	if lit, ok := a.(*ast.BasicLit); ok && lit.Kind == token.STRING {
		raw, _ := strconv.Unquote(lit.Value)
		return fraction.MatchString(raw)
	}
	if c, ok := a.(*ast.CallExpr); ok {
		if id(c.Fun) == "RatString" {
			return true
		}
		if sel, ok := c.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "String" && unsafeWire(s.TypeOf(sel.X)) {
			return true
		}
		for _, arg := range c.Args {
			if s.rational(arg) {
				return true
			}
		}
	}
	return false
}
func (s *scan) checked(err ast.Expr, after token.Pos) bool {
	e, ok := err.(*ast.Ident)
	if !ok || e.Name == "_" || s.ObjectOf(e) == nil {
		return false
	}
	same := func(v ast.Expr) bool { i, ok := v.(*ast.Ident); return ok && s.ObjectOf(i) == s.ObjectOf(e) }
	checked, overwritten := false, false
	ast.Inspect(s.decl, func(n ast.Node) bool {
		if n == nil || checked || overwritten {
			return false
		}
		if n.Pos() < after {
			return true
		}
		switch x := n.(type) {
		case *ast.AssignStmt:
			for _, v := range x.Lhs {
				if same(v) {
					overwritten = true
				}
			}
		case *ast.IfStmt:
			if cmp, ok := x.Cond.(*ast.BinaryExpr); ok && (cmp.Op == token.NEQ || cmp.Op == token.EQL) && len(x.Body.List) > 0 {
				if same(cmp.X) && id(cmp.Y) == "nil" || same(cmp.Y) && id(cmp.X) == "nil" {
					failure := x.Body
					if cmp.Op == token.EQL {
						failure, _ = x.Else.(*ast.BlockStmt)
					}
					if failure != nil && len(failure.List) > 0 {
						_, checked = failure.List[len(failure.List)-1].(*ast.ReturnStmt)
					}
				}
			}
		case *ast.ReturnStmt:
			for _, v := range x.Results {
				if same(v) {
					checked = true
				}
			}
		}
		return true
	})
	return checked
}
func (s *scan) conversion(x ast.Node, lhs, rhs []ast.Expr) {
	for i, v := range rhs {
		if i < len(lhs) {
			if obj := s.ref(lhs[i]); obj != nil {
				if s.rational(v) {
					s.raw[obj] = true
				}
				if source, ok := s.scales[s.ref(v)]; ok {
					s.scales[obj] = source
				}
			}
		}
		call, ok := v.(*ast.CallExpr)
		if !ok || s.sym(call.Fun) != "gelt/internal/money.NewWireDecimal" {
			continue
		}
		if len(lhs) < 2 || !s.checked(lhs[1], x.End()) {
			s.hit("W", x, "unchecked wire error")
		}
		if i < len(lhs) && len(call.Args) == 2 {
			if obj := s.ref(lhs[i]); obj != nil {
				s.scales[obj] = s.text(call.Args[1])
			}
			scale := moneyScale(id(lhs[i]))
			if scale == 0 {
				scale = moneyScale(id(call.Args[0]))
			}
			if scale != 0 && s.text(call.Args[1]) != strconv.Itoa(scale) {
				s.hit("W", x, "wire scale")
			}
		}
	}
}

var brokerImport = set{"cmd/gelt-attended": true, "cmd/gelt-btc-paper": true, "internal/brk150/sampling": true, "pkg/ai": true, "pkg/server": true, "pkg/shadow": true}

func (s *scan) lock(n ast.Node) {
	switch x := n.(type) {
	case *ast.ImportSpec:
		p, _ := strconv.Unquote(x.Path.Value)
		if strings.HasPrefix(p, "github.com/alpacahq/alpaca-trade-api-go") || p == "gelt/research" || strings.HasPrefix(p, "gelt/research/") || p == "gelt/pkg/broker" && !brokerImport[path.Dir(s.name)] {
			s.hit("L", x, "runtime import "+p)
		}
	case *ast.CallExpr:
		switch id(x.Fun) {
		case "ExecuteMCPOrder", "ExecuteSandboxOrder":
			s.hit("L", x, "execution call")
		case "Submit", "Cancel", "NewPaperOrderAdapter", "NewExecutionClient", "NewOrderClient", "PlaceOrder", "SubmitOrder", "CancelOrder":
			if path.Dir(s.name) != "pkg/broker" {
				s.hit("L", x, "execution call")
			}
		}
	case *ast.BasicLit:
		if x.Kind == token.STRING && path.Dir(s.name) != "pkg/broker" {
			v, _ := strconv.Unquote(x.Value)
			if strings.Contains(v, "/v2/orders") {
				s.hit("L", x, "order endpoint")
			}
		}
	case *ast.CompositeLit:
		if id(x.Type) == "ExecutionClient" || id(x.Type) == "OrderClient" {
			s.hit("L", x, "execution client")
		}
	}
}

func (s *scan) check() []finding {
	for _, name := range slices.Sorted(maps.Keys(s.files)) {
		file := s.files[name]
		s.name = name
		s.fields = map[*ast.Field]bool{}
		s.raw = map[types.Object]bool{}
		s.scales = map[types.Object]string{}
		s.imports = map[string]string{}
		s.taint = map[types.Object]bool{}
		for _, imp := range file.Imports {
			p, _ := strconv.Unquote(imp.Path.Value)
			alias := path.Base(p)
			if imp.Name != nil {
				alias = imp.Name.Name
			}
			s.imports[alias] = p
		}
		risk := strings.HasPrefix(name, "internal/guard/") || name == "pkg/risk/risk.go" || name == "pkg/risk/circuit_breaker.go" || name == "pkg/risk/drawdown_breaker.go" || name == "pkg/risk/vol_sizer.go"
		m1 := exact(name)
		for _, decl := range file.Decls {
			s.scope = ""
			s.decl = decl
			if f, ok := decl.(*ast.FuncDecl); ok {
				s.scope = f.Name.Name
				if f.Recv != nil {
					s.scope = id(f.Recv.List[0].Type) + "." + s.scope
				}
				if raw := s.text(f); strings.Contains(raw, "Post") || strings.Contains(raw, "Do") || strings.Contains(raw, "RoundTrip") {
					s.retries(f)
				}
			}
			ast.Inspect(decl, func(n ast.Node) bool {
				if n == nil {
					return false
				}
				if v, ok := n.(*ast.TypeSpec); ok && s.scope != "TelemetryServer.handleShadow" {
					s.scope = v.Name.Name
				}
				if m1 {
					s.m1(n)
				}
				s.m2(n, risk)
				s.wire(n)
				s.lock(n)
				return true
			})
		}
	}
	return s.hits
}
