package archcheck

import (
	"go/ast"
	"go/constant"
	"go/token"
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
		ast.Inspect(body, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			switch id(call.Fun) {
			case "Post", "PostForm":
				s.hit("17", call, "unproven mutating retry")
			case "Do", "RoundTrip":
				if len(call.Args) == 0 {
					return true
				}
				req := id(call.Args[0])
				ctx, ok := reqs[req]
				if ok && (!bounded(loop) || ctx == "" || !deadlines[ctx] || !s.proven(f, body, req, ctx, call.Pos())) {
					s.hit("17", call, "unproven mutating retry")
				}
			}
			return true
		})
		return true
	})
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
