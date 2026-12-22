package archcheck

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"strconv"
	"strings"
)

func mutating(e ast.Expr) bool {
	switch id(e) {
	case "MethodPost", "MethodPut", "MethodPatch", "MethodDelete":
		return true
	}
	if lit, ok := e.(*ast.BasicLit); ok {
		v, _ := strconv.Unquote(lit.Value)
		switch v {
		case "POST", "PUT", "PATCH", "DELETE":
			return true
		}
	}
	return false
}

func bounded(loop *ast.ForStmt) bool {
	if loop == nil {
		return false
	}
	init, ok := loop.Init.(*ast.AssignStmt)
	if !ok || len(init.Lhs) != 1 || len(init.Rhs) != 1 {
		return false
	}
	start, ok := init.Rhs[0].(*ast.BasicLit)
	if !ok || start.Value != "0" {
		return false
	}
	cmp, ok := loop.Cond.(*ast.BinaryExpr)
	if !ok || cmp.Op != token.LSS || id(cmp.X) != id(init.Lhs[0]) {
		return false
	}
	max, ok := cmp.Y.(*ast.BasicLit)
	if !ok {
		return false
	}
	count, err := strconv.Atoi(max.Value)
	step, ok := loop.Post.(*ast.IncDecStmt)
	return err == nil && count > 0 && count <= 100 && ok && step.Tok == token.INC && id(step.X) == id(cmp.X)
}

func (s *scan) retries(f *ast.FuncDecl) {
	if f.Body == nil {
		return
	}
	reqs := map[string]string{}
	methods := set{}
	deadlines := set{}
	ast.Inspect(f.Body, func(n ast.Node) bool {
		if spec, ok := n.(*ast.ValueSpec); ok {
			var lhs []ast.Expr
			for _, v := range spec.Names {
				lhs = append(lhs, v)
			}
			n = &ast.AssignStmt{Lhs: lhs, Rhs: spec.Values}
		}
		switch a := n.(type) {
		case *ast.AssignStmt:
			if len(a.Rhs) == 0 || len(a.Lhs) == 0 {
				return true
			}
			lhs := id(a.Lhs[0])
			if ctx, ok := reqs[id(a.Rhs[0])]; ok {
				reqs[lhs] = ctx
			}
			if mutating(a.Rhs[0]) {
				methods[lhs] = true
			}
			call, ok := a.Rhs[0].(*ast.CallExpr)
			if !ok {
				return true
			}
			switch s.sym(call.Fun) {
			case "context.WithTimeout", "context.WithDeadline":
				deadlines[lhs] = true
			case "net/http.NewRequest", "net/http.NewRequestWithContext":
				idx := 0
				ctx := ""
				if id(call.Fun) == "NewRequestWithContext" && len(call.Args) > 0 {
					idx = 1
					ctx = id(call.Args[0])
				}
				if len(call.Args) > idx && (mutating(call.Args[idx]) || methods[id(call.Args[idx])]) {
					reqs[lhs] = ctx
				}
			}
		}
		return true
	})
	logs := map[*ast.CallExpr]bool{}
	ast.Inspect(f.Body, func(n ast.Node) bool {
		var loop *ast.ForStmt
		var body *ast.BlockStmt
		switch l := n.(type) {
		case *ast.ForStmt:
			loop = l
			body = l.Body
		case *ast.RangeStmt:
			body = l.Body
		default:
			return true
		}
		// Every direct POST helper creates its own request. It cannot carry
		// a caller-bound idempotency header or a caller-bound context.
		var candidates []*ast.CallExpr
		sent := false
		ast.Inspect(body, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			if s.retryLog(call) {
				candidates = append(candidates, call)
			}
			switch id(call.Fun) {
			case "Post", "PostForm":
				sent = true
				s.hit("17", call, "unproven mutating retry")
			case "Do", "RoundTrip":
				if len(call.Args) == 0 {
					return true
				}
				sent = true
				req := id(call.Args[0])
				ctx, ok := reqs[req]
				if ok && (!bounded(loop) || ctx == "" || !deadlines[ctx] || !s.proven(f, body, req, ctx, call.Pos())) {
					s.hit("17", call, "unproven mutating retry")
				}
			}
			return true
		})
		if sent {
			for _, call := range candidates {
				logs[call] = true
			}
		}
		return true
	})
	if len(logs) > 0 {
		s.checkRetryLogs(f, logs)
	}
}

// Check the evidence on the request being sent. Restrict the accepted
// retry idiom to a pre-loop key, deadline, Retry-After based delay and
// a context-aware wait, as used in notify.Webhook.send.
func (s *scan) proven(f *ast.FuncDecl, body *ast.BlockStmt, req, ctx string, send token.Pos) bool {
	var key, header, delay string
	var waited, cancel, deadline, conditional, guard bool
	ast.Inspect(f.Body, func(n ast.Node) bool {
		if n == nil {
			return false
		}
		in := body.Pos() < n.Pos() && n.End() < body.End()
		switch x := n.(type) {
		case *ast.AssignStmt:
			if len(x.Lhs) == 0 || len(x.Rhs) == 0 {
				return true
			}
			call, ok := x.Rhs[0].(*ast.CallExpr)
			if !ok {
				return true
			}
			switch id(call.Fun) {
			case "WithTimeout", "WithDeadline":
				deadline = deadline || x.Pos() < body.Pos() && id(x.Lhs[0]) == ctx
			case "Get":
				if in && len(call.Args) > 0 && s.text(call.Args[0]) == `"Retry-After"` {
					header = id(x.Lhs[0])
				}
			case "backoff":
				if in && header != "" && len(call.Args) > 1 && id(call.Args[1]) == header {
					delay = id(x.Lhs[0])
				}
			}
		case *ast.IfStmt:
			if in && x.Pos() < send && s.text(x.Cond) == "h.Idempotent" {
				conditional = true
			}
			if in && x.Pos() > send && len(x.Body.List) > 0 {
				cond := x.Cond
				if b, ok := cond.(*ast.BinaryExpr); ok && b.Op == token.LOR {
					cond = b.X
				}
				if _, ok := x.Body.List[0].(*ast.ReturnStmt); ok && s.text(cond) == "!h.Idempotent" {
					guard = true
				}
			}
		case *ast.CallExpr:
			switch id(x.Fun) {
			case "Set":
				if x.Pos() < send && len(x.Args) == 2 && s.text(x.Fun) == req+".Header.Set" && s.text(x.Args[0]) == `"Idempotency-Key"` {
					value := x.Args[1]
					if c, ok := value.(*ast.CallExpr); ok && id(c.Fun) == "EncodeToString" && len(c.Args) == 1 {
						value = c.Args[0]
					}
					if sl, ok := value.(*ast.SliceExpr); ok {
						value = sl.X
					}
					key = id(value)
				}
			case "After":
				waited = waited || in && delay != "" && len(x.Args) == 1 && id(x.Args[0]) == delay
			case "Done":
				cancel = cancel || in && s.text(x.Fun) == ctx+".Done"
			}
		}
		return true
	})
	if conditional && !guard || key == "" || !deadline || !cancel || !waited {
		return false
	}
	var before, initialized, mutated bool
	record := func(index int, values []ast.Expr) {
		initialized = false
		if index >= len(values) {
			return
		}
		value := s.Types[values[index]].Value
		if value != nil && value.Kind() == constant.String {
			initialized = strings.TrimSpace(constant.StringVal(value)) != ""
		}
	}
	ast.Inspect(f.Body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.Ident:
			if x.Name == key && s.Defs[x] != nil {
				if x.Pos() < body.Pos() {
					before = true
				} else {
					mutated = true
				}
			}
		case *ast.ValueSpec:
			if x.Pos() < body.Pos() {
				for i, v := range x.Names {
					if v.Name == key {
						record(i, x.Values)
					}
				}
			}
		case *ast.AssignStmt:
			for i, lhs := range x.Lhs {
				if id(lhs) == key && x.Pos() < body.Pos() {
					record(i, x.Rhs)
				}
				if idx, ok := lhs.(*ast.IndexExpr); ok {
					lhs = idx.X
				}
				if id(lhs) == key && x.Pos() >= body.Pos() {
					mutated = true
				}
			}
		case *ast.CallExpr:
			if id(x.Fun) == "Read" && len(x.Args) > 0 && s.text(x.Args[0]) == key+"[:]" {
				if x.Pos() >= body.Pos() {
					mutated = true
				} else if s.sym(x.Fun) == "crypto/rand.Read" {
					initialized = true
				}
			}
		}
		return true
	})
	return before && initialized && !mutated
}

func (s *scan) retryLog(call *ast.CallExpr) bool {
	pkg, method, ok := strings.Cut(s.sym(call.Fun), ".")
	if !ok {
		if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
			if factory, ok := sel.X.(*ast.CallExpr); ok {
				switch s.sym(factory.Fun) {
				case "log.Default":
					pkg = "log"
				case "log/slog.Default":
					pkg = "log/slog"
				}
				method = sel.Sel.Name
			}
		}
	}
	switch pkg {
	case "fmt":
		switch method {
		case "Print", "Println", "Printf", "Fprint", "Fprintln", "Fprintf":
			return true
		}
	case "log":
		switch method {
		case "Print", "Println", "Printf", "Fatal", "Fatalf", "Fatalln", "Panic", "Panicf", "Panicln", "Output":
			return true
		}
	case "log/slog":
		switch strings.TrimSuffix(method, "Context") {
		case "Debug", "Info", "Warn", "Error", "Log", "LogAttrs":
			return true
		}
	}
	return false
}

func (s *scan) sensitiveHeader(e ast.Expr) bool {
	v := s.Types[e].Value
	if v == nil || v.Kind() != constant.String {
		return false
	}
	h := strings.ToLower(constant.StringVal(v))
	return h == "authorization" || h == "proxy-authorization" || strings.HasPrefix(h, "apca-api-") ||
		strings.HasPrefix(h, "x-") && (strings.HasSuffix(h, "-key") || strings.HasSuffix(h, "-token") || strings.HasSuffix(h, "-secret"))
}

func sensitiveName(name string) bool {
	name = strings.ToLower(strings.ReplaceAll(name, "_", ""))
	return strings.HasSuffix(name, "token") || strings.HasSuffix(name, "secret") || strings.HasSuffix(name, "apikey") ||
		strings.HasSuffix(name, "secretkey") || strings.HasSuffix(name, "authorization") || name == "authheader" || name == "password"
}

// Inspect arguments, including formatting and structured attributes. Redact
// protects its own subtree only, never a sibling in the same call.
func (s *scan) rawRetryValue(e ast.Expr, aliases map[types.Object]bool) bool {
	raw := false
	ast.Inspect(e, func(n ast.Node) bool {
		if raw {
			return false
		}
		switch x := n.(type) {
		case *ast.CallExpr:
			if s.sym(x.Fun) == "gelt/pkg/notify.Redact" {
				return false
			}
			if (id(x.Fun) == "Get" || id(x.Fun) == "Values") && len(x.Args) == 1 && s.sensitiveHeader(x.Args[0]) {
				raw = true
			}
		case *ast.IndexExpr:
			raw = s.sensitiveHeader(x.Index)
		case *ast.Ident:
			obj := s.ObjectOf(x)
			if _, ok := obj.(*types.Const); !ok {
				value, known := aliases[obj]
				raw = value || !known && sensitiveName(x.Name)
			}
		}
		return !raw
	})
	return raw
}

// Track local copies in source order using object identity so unrelated
// bindings with the same spelling do not inherit a sensitive header read.
func (s *scan) checkRetryLogs(f *ast.FuncDecl, logs map[*ast.CallExpr]bool) {
	aliases := map[types.Object]bool{}
	declared := map[types.Object]*ast.BlockStmt{}
	record := func(lhs, rhs ast.Expr, block *ast.BlockStmt, replace, raw bool) {
		name, ok := ast.Unparen(lhs).(*ast.Ident)
		if !ok || name.Name == "_" {
			return
		}
		obj := s.ObjectOf(name)
		if obj == nil {
			return
		}
		if s.Defs[name] != nil {
			declared[obj] = block
		}
		if rhs == nil {
			return
		}
		// Only an explicit redaction or marker overrides a sensitive name.
		call, called := ast.Unparen(rhs).(*ast.CallExpr)
		v := s.Types[rhs].Value
		if called && s.sym(call.Fun) == "gelt/pkg/notify.Redact" ||
			v != nil && v.Kind() == constant.String && strings.EqualFold(constant.StringVal(v), "[redacted]") {
			// A nested conditional assignment may never run. Only clear
			// a previous read on a direct write in the declaring block.
			if replace && (s.Defs[name] != nil || block != nil && declared[obj] == block) {
				aliases[obj] = false
			}
		} else if raw || sensitiveName(name.Name) {
			aliases[obj] = true
		}
	}
	ast.PreorderStack(f.Body, nil, func(n ast.Node, stack []ast.Node) bool {
		switch x := n.(type) {
		case *ast.AssignStmt:
			block, _ := stack[len(stack)-1].(*ast.BlockStmt)
			replace := x.Tok == token.ASSIGN || x.Tok == token.DEFINE
			if len(x.Lhs) == len(x.Rhs) {
				// Go evaluates all RHS expressions before the first write.
				raw := make([]bool, len(x.Rhs))
				for i, rhs := range x.Rhs {
					raw[i] = s.rawRetryValue(rhs, aliases)
				}
				for i, lhs := range x.Lhs {
					record(lhs, x.Rhs[i], block, replace, raw[i])
				}
			} else if x.Tok == token.DEFINE {
				for _, lhs := range x.Lhs {
					record(lhs, nil, block, false, false)
				}
			}
		case *ast.ValueSpec:
			// Local var specs sit under a GenDecl and a DeclStmt.
			var block *ast.BlockStmt
			if len(stack) >= 3 {
				block, _ = stack[len(stack)-3].(*ast.BlockStmt)
			}
			for i, lhs := range x.Names {
				if len(x.Names) == len(x.Values) {
					record(lhs, x.Values[i], block, true, s.rawRetryValue(x.Values[i], aliases))
				} else {
					record(lhs, nil, block, false, false)
				}
			}
		case *ast.CallExpr:
			if logs[x] {
				for _, arg := range x.Args {
					if s.rawRetryValue(arg, aliases) {
						s.hit("17", x, "unredacted sensitive retry log")
						break
					}
				}
			}
		}
		return true
	})
}
