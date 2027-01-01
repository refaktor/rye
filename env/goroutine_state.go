package env

// ForkForGoroutine creates execution-local state, not a snapshot of the whole heap.
// Contexts, symbols, generic dispatch and runtime services remain shared.
//
// Their synchronization and the ownership of mutable language values are separatea
// concerns not solved here.
//
// This constructor does not make concurrent context mutation safe.
// Call from the goroutine that owns ps, before publishing the child. A frozen
// parent (never mutated after publication) may also be forked from other
// goroutines; each fork reads immutable fields and produces an isolated child

// More on this... benefits:
// * gives each goroutine it's own evaluator state (Args, Stack, Ser/Res, DeferBlocks, ContextStack, 3 Flags, Inj, Forced result -- returns (TODO -- maybe we remove this?)
// * prevents workers inheriting caller return/error/interrupt state or races on shared Args
// * Shares word index as pointer (mutex protects it)
// * copies paths, dialect, embedded/wasm mode, effect mode, limits, proc args
// * keeps shared Ctx, PCtx, Gen, LiveObj, TaskScope (TODO: review if LiveObj ideas still makes sense)
// Doesn't do:
// * no heap isolation (captured contexts, closures, native resources, mutexes, ...)
// * RyeCtx is not concurrency safe by this
// * No completion/result/error channel: it only prepares local evaluator state. go/go-with still do not return worker results; spawn adds task completion separately.
// * No cancellation.
// * No aggregate operation budget across descendant tasks.
// * No protection for shared runtime registries/services such as Gen, logs, or effect services.
// *  No automatic thread-safety for callbacks such as GetHistoryLast.
// * Safety depends on call discipline: it should be called by the goroutine that owns ps before publishing the child, or from a frozen parent that is never mutated afterward
// So this is just a first step in the righ direction ... it doesn't just produce a safe concurrent story for Rye
func (ps *ProgramState) ForkForGoroutine() *ProgramState {
	return &ProgramState{
		TaskScope:    ps.TaskScope,
		Ctx:          ps.Ctx,
		PCtx:         ps.PCtx,
		Idx:          ps.Idx,
		Gen:          ps.Gen,
		Args:         make([]int, 6),
		ScriptPath:   ps.ScriptPath,
		WorkingPath:  ps.WorkingPath,
		AllowMod:     ps.AllowMod,
		LiveObj:      ps.LiveObj,
		Dialect:      ps.Dialect,
		Embedded:     ps.Embedded,
		ProcessArgs:  cloneProcessArgs(ps.ProcessArgs),
		EmbeddedFS:   ps.EmbeddedFS,
		EffectMode:   ps.EffectMode,
		MaxCallDepth: ps.MaxCallDepth,
		MaxOps:       ps.MaxOps,
		Deadline:     ps.Deadline,
		// Preserve consumed budget at spawn, but subsequent accounting is local.
		// MaxOps is not an aggregate budget across all descendant forsk
		OpsCount:       ps.OpsCount,
		GetHistoryLast: ps.GetHistoryLast,
		BlockLine:      -1,
	}
}
