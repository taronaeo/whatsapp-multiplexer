package hooks

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"sync"

	"github.com/taronaeo/whatsapp-multiplexer/internal/config"
	"github.com/taronaeo/whatsapp-multiplexer/internal/store"
)

// WamHookInfo describes a hook that admins can switch on and off in Settings.
// Each hook registers one from its own file's init():
//
//	func init() { hooks.WamRegister(hooks.WamHookInfo{Name: "office-hours", ...}) }
//
// and is compiled in by a blank import in cmd/server/hooks.go.
type WamHookInfo struct {
	Name        string // unique id; actions are attributed to "hook:<name>"
	Title       string // shown in Settings, e.g. "Moderation"
	Description string // one sentence shown in Settings
	// DefaultOn is whether the hook runs when no admin has switched it yet.
	DefaultOn func(cfg *config.WamConfig) bool
	// Build creates the hook. Return an error saying what to fix when it can't
	// run (missing config, bad endpoint...): it is shown to the admin.
	Build func(env WamHookEnv) (WamHook, error)
}

// WamHookEnv is what Build gets to construct a hook.
type WamHookEnv struct {
	Config *config.WamConfig
	Store  *store.WamStore
	Log    *slog.Logger
}

// WamChecker is optionally implemented by hooks: WamCheck runs when the hook is
// switched on (e.g. a test call to an external service) and its error stops it
// from being switched on.
type WamChecker interface {
	WamCheck(ctx context.Context) error
}

var (
	wamRegistryMu sync.Mutex
	wamRegistry   []WamHookInfo
)

// WamRegister makes a hook known. Call it from init(). It panics on a duplicate
// or incomplete registration, so mistakes show up at start-up.
func WamRegister(info WamHookInfo) {
	if info.Name == "" || info.Build == nil {
		panic("hooks.WamRegister: Name and Build are required")
	}
	wamRegistryMu.Lock()
	defer wamRegistryMu.Unlock()
	for _, r := range wamRegistry {
		if r.Name == info.Name {
			panic(fmt.Sprintf("hooks.WamRegister: hook %q registered twice", info.Name))
		}
	}
	if info.Title == "" {
		info.Title = info.Name
	}
	wamRegistry = append(wamRegistry, info)
}

// WamRegistered returns the registered hooks, sorted by title.
func WamRegistered() []WamHookInfo {
	wamRegistryMu.Lock()
	defer wamRegistryMu.Unlock()
	out := append([]WamHookInfo(nil), wamRegistry...)
	sort.Slice(out, func(i, j int) bool { return out[i].Title < out[j].Title })
	return out
}
