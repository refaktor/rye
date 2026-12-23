package evaldo

import "github.com/refaktor/rye/env"

type functionContract struct {
	params []validationField
	result *validationField
}

func newValidatedFunction(ps *env.ProgramState, spec, code, _, _, _ env.Object) env.Object {
	block, ok := spec.(env.Block)
	if !ok {
		return MakeArgError2(ps, 1, []env.Type{env.BlockType}, `fn\v`, spec)
	}
	body, ok := code.(env.Block)
	if !ok {
		return MakeArgError2(ps, 2, []env.Type{env.BlockType}, `fn\v`, code)
	}
	schema, err := compileValidation(ps, block)
	if err != nil {
		return MakeBuiltinError(ps, err.Error(), `fn\v`)
	}
	if len(schema.rules)+len(schema.validators)+len(schema.exclusives) > 0 || schema.ownFields || schema.rejectUnknown {
		return MakeBuiltinError(ps, "expected named positional fields, not record-wide rules", `fn\v`)
	}
	c := &functionContract{params: schema.fields}
	var words []env.Object
	for i, f := range schema.fields {
		if f.name == "returns" {
			if i+1 != len(schema.fields) {
				return MakeBuiltinError(ps, "returns: must be last", `fn\v`)
			}
			c.result = &schema.fields[i]
			c.params = schema.fields[:i]
			break
		}
		words = append(words, env.Word{Index: f.index})
	}
	fn := env.NewFunctionC(*env.NewBlock(*env.NewTSeries(words)), body, ps.Ctx, false, false, "")
	fn.Lexical = true
	fn.Contract = c
	return *fn
}

func (c *functionContract) Normalize(ps *env.ProgramState, index int, value env.Object) env.Object {
	f := c.result
	if index >= 0 {
		if index >= len(c.params) {
			return MakeBuiltinError(ps, "contract arity mismatch", `fn\v`)
		}
		f = &c.params[index]
	}
	if f == nil {
		return value
	}
	errs := map[string]env.Object{}
	v := applyValidationRules(ps, value, f.rules, f.name, errs)
	if len(errs) > 0 {
		ps.FailureFlag = true
		return env.NewError4(403, "validation error: "+f.name, nil, errs)
	}
	return v
}

// Explicit calls normalize into private storage, never rewriting a caller's slice.
func callContractArgs(fn env.Function, ps *env.ProgramState, ctx *env.RyeCtx, reuse *env.ProgramState, args ...env.Object) {
	child, cleanup, ok := setupFunctionCall(fn, ps, ctx, len(args), reuse)
	if !ok {
		return
	}
	defer cleanup.run()
	values := make([]env.Object, len(args))
	for i, v := range args {
		values[i] = fn.Contract.Normalize(ps, i, v)
		if ps.FailureFlag || ps.ErrorFlag {
			ps.Res = values[i]
			child.OpsCount = ps.OpsCount
			return
		}
	}
	child.OpsCount = ps.OpsCount
	for i, v := range values {
		child.Ctx.BindParameter(child.Args[i], v)
	}
	if len(values) > 0 {
		EvalBlockInj(child, values[0], true)
	} else {
		Eval(child)
	}
	finalizeFunctionCall(ps, child, "validated function")
	ps.OpsCount = child.OpsCount
	if !ps.FailureFlag && !ps.ErrorFlag {
		ps.Res = fn.Contract.Normalize(ps, -1, ps.Res)
	}
	child.OpsCount = ps.OpsCount
}
