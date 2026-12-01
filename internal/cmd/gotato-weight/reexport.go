package main

import "go/ast"

// reexportsType reports whether s is an alias of the type of the same name in
// another package: type X = pkg.X.
func reexportsType(s *ast.TypeSpec) bool {
	return s.Assign.IsValid() && namesSame(s.Type, s.Name.Name)
}

// reexportsValue reports whether the i-th name of s is set to the constant or
// variable of the same name in another package: const X = pkg.X.
func reexportsValue(s *ast.ValueSpec, i int) bool {
	return s.Type == nil && len(s.Values) == len(s.Names) && namesSame(s.Values[i], s.Names[i].Name)
}

// reexportsFunc reports whether d is a function whose body only returns the
// call of the function of the same name in another package, with or without
// type arguments: func X(a A) B { return pkg.X(a) }.
func reexportsFunc(d *ast.FuncDecl) bool {
	if d.Recv != nil || d.Body == nil || len(d.Body.List) != 1 {
		return false
	}
	ret, ok := d.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(ret.Results) != 1 {
		return false
	}
	call, ok := ret.Results[0].(*ast.CallExpr)
	if !ok {
		return false
	}
	fun := call.Fun
	switch f := fun.(type) {
	case *ast.IndexExpr:
		fun = f.X
	case *ast.IndexListExpr:
		fun = f.X
	}
	return namesSame(fun, d.Name.Name)
}

// namesSame reports whether e is pkg.name, a name of another package.
func namesSame(e ast.Expr, name string) bool {
	sel, ok := e.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != name {
		return false
	}
	_, isPackage := sel.X.(*ast.Ident)
	return isPackage
}
