package evaldo

import (
	"sync"

	"github.com/refaktor/rye/env"
)

// ryeSyncStore is a concurrency-safe key-value map holding arbitrary Rye objects.
type ryeSyncStore struct {
	mu   sync.RWMutex
	data map[string]env.Object
}

func newRyeSyncStore() *ryeSyncStore {
	return &ryeSyncStore{
		data: make(map[string]env.Object),
	}
}

func getSyncStore(ps *env.ProgramState, arg env.Object, name string) (*ryeSyncStore, env.Object) {
	nat, ok := arg.(env.Native)
	if !ok {
		ps.FailureFlag = true
		return nil, MakeArgError(ps, 1, []env.Type{env.NativeType}, name)
	}
	store, ok := nat.Value.(*ryeSyncStore)
	if !ok {
		ps.FailureFlag = true
		return nil, MakeBuiltinError(ps, "Expected Sync-store native value.", name)
	}
	return store, nil
}

var Builtins_sync_store = map[string]*env.Builtin{

	// Args:
	// * none
	// Returns:
	// * native Sync-store object safe for concurrent access across goroutines and HTTP handlers
	"sync-store": {
		Effect: env.EffNone,
		Argsn:  0,
		Doc:    "Creates a new concurrency-safe key-value store that can hold arbitrary Rye values.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			return *env.NewNative(ps.Idx, newRyeSyncStore(), "Sync-store")
		},
	},

	// Args:
	// * store: Sync-store native object
	// * key: String key
	// Returns:
	// * the stored Rye value, or failure if key is not present
	"Sync-store//Get": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Gets a value by string key from a Sync-store, failing if the key is not found.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			store, errObj := getSyncStore(ps, arg0, "Sync-store//Get")
			if errObj != nil {
				return errObj
			}
			key, ok := arg1.(env.String)
			if !ok {
				ps.FailureFlag = true
				return MakeArgError(ps, 2, []env.Type{env.StringType}, "Sync-store//Get")
			}
			store.mu.RLock()
			val, exists := store.data[key.Value]
			store.mu.RUnlock()
			if !exists {
				ps.FailureFlag = true
				return MakeBuiltinError(ps, "Key not found in Sync-store: "+key.Value, "Sync-store//Get")
			}
			return val
		},
	},

	// Args:
	// * store: Sync-store native object
	// * key: String key
	// Returns:
	// * boolean true if key exists in store, false otherwise
	"Sync-store//Has?": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Returns true if the string key exists in the Sync-store, false otherwise.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			store, errObj := getSyncStore(ps, arg0, "Sync-store//Has?")
			if errObj != nil {
				return errObj
			}
			key, ok := arg1.(env.String)
			if !ok {
				ps.FailureFlag = true
				return MakeArgError(ps, 2, []env.Type{env.StringType}, "Sync-store//Has?")
			}
			store.mu.RLock()
			_, exists := store.data[key.Value]
			store.mu.RUnlock()
			return *env.NewBoolean(exists)
		},
	},

	// Args:
	// * store: Sync-store native object
	// * key: String key
	// * value: Any Rye value to store
	// Returns:
	// * the Sync-store object for chaining
	"Sync-store//Set!": {
		Effect: env.EffNone,
		Argsn:  3,
		Doc:    "Sets a string key to any Rye value in a Sync-store.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			store, errObj := getSyncStore(ps, arg0, "Sync-store//Set!")
			if errObj != nil {
				return errObj
			}
			key, ok := arg1.(env.String)
			if !ok {
				ps.FailureFlag = true
				return MakeArgError(ps, 2, []env.Type{env.StringType}, "Sync-store//Set!")
			}
			store.mu.Lock()
			store.data[key.Value] = arg2
			store.mu.Unlock()
			return arg0
		},
	},

	// Args:
	// * store: Sync-store native object
	// * key: String key
	// Returns:
	// * the Sync-store object for chaining
	"Sync-store//Delete!": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Deletes a string key from a Sync-store.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			store, errObj := getSyncStore(ps, arg0, "Sync-store//Delete!")
			if errObj != nil {
				return errObj
			}
			key, ok := arg1.(env.String)
			if !ok {
				ps.FailureFlag = true
				return MakeArgError(ps, 2, []env.Type{env.StringType}, "Sync-store//Delete!")
			}
			store.mu.Lock()
			delete(store.data, key.Value)
			store.mu.Unlock()
			return arg0
		},
	},

	// Args:
	// * store: Sync-store native object
	// Returns:
	// * Block of string keys currently in the Sync-store
	"Sync-store//Keys?": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Returns a Block of all string keys currently in the Sync-store.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			store, errObj := getSyncStore(ps, arg0, "Sync-store//Keys?")
			if errObj != nil {
				return errObj
			}
			store.mu.RLock()
			keys := make([]env.Object, 0, len(store.data))
			for k := range store.data {
				keys = append(keys, *env.NewString(k))
			}
			store.mu.RUnlock()
			return *env.NewBlock(*env.NewTSeries(keys))
		},
	},

	// Args:
	// * store: Sync-store native object
	// Returns:
	// * Integer count of entries in the Sync-store
	"Sync-store//Len?": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Returns the number of entries in the Sync-store.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			store, errObj := getSyncStore(ps, arg0, "Sync-store//Len?")
			if errObj != nil {
				return errObj
			}
			store.mu.RLock()
			n := len(store.data)
			store.mu.RUnlock()
			return *env.NewInteger(int64(n))
		},
	},

	// Args:
	// * store: Sync-store native object
	// Returns:
	// * the Sync-store object for chaining
	"Sync-store//Clear!": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Removes all entries from the Sync-store.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			store, errObj := getSyncStore(ps, arg0, "Sync-store//Clear!")
			if errObj != nil {
				return errObj
			}
			store.mu.Lock()
			store.data = make(map[string]env.Object)
			store.mu.Unlock()
			return arg0
		},
	},
}
