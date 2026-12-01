package evaldo

import "github.com/refaktor/rye/env"

// runValidationBlock evaluates a user supplied predicate or transformation while
// isolating it from the caller's evaluator state. Validation predicates must not
// be able to consume the surrounding code, leak return/failure flags, or leave a
// stale result behind.
func runValidationBlock(es *env.ProgramState, block env.Block, value env.Object) (result env.Object, failed bool) {
	ser, res := es.Ser, es.Res
	err, fail, ret := es.ErrorFlag, es.FailureFlag, es.ReturnFlag
	defer func() { es.Ser, es.Res = ser, res; es.ErrorFlag, es.FailureFlag, es.ReturnFlag = err, fail, ret }()
	es.ErrorFlag, es.FailureFlag, es.ReturnFlag = false, false, false
	es.Ser = block.Series
	es.Ser.Reset()
	EvalBlockInj(es, value, true)
	return es.Res, es.ErrorFlag || es.FailureFlag || es.ReturnFlag
}

// EvalValidationCondition evaluates a validation/check predicate. Boolean true
// and positive integers are accepted, matching both validation and CLI rules.
// The caller's evaluator state is restored before returning.
func EvalValidationCondition(es *env.ProgramState, block env.Block, value env.Object) bool {
	result, failed := runValidationBlock(es, block, value)
	if failed {
		return false
	}
	switch v := result.(type) {
	case env.Boolean:
		return v.Value
	case env.Integer:
		return v.Value > 0
	}
	return false
}
