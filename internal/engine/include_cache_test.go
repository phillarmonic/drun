package engine

import (
	"io"
	"testing"
	"time"

	"github.com/phillarmonic/drun/v2/internal/cache"
)

func TestSetCacheEnabledReachesRemoteIncludes(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // os.UserHomeDir reads this on Windows

	// Nothing listens on this port, so only the cache can supply the include.
	const url = "https://127.0.0.1:1/shared.drun"
	const shared = `version: 2.0

project "shared":

task "hello":
	info "hi"
`
	program, err := ParseString(`version: 2.0

project "app":
	include "` + url + `"

task "main":
	info "main"
`)
	if err != nil {
		t.Fatalf("ParseString() error = %v", err)
	}

	eng := NewEngine(io.Discard)
	defer eng.Cleanup()
	if cacheErr := eng.SetCacheEnabled(true); cacheErr != nil {
		t.Fatalf("SetCacheEnabled() error = %v", cacheErr)
	}
	if setErr := eng.cacheManager.Set(cache.GenerateKey(url, ""), []byte(shared), time.Minute); setErr != nil {
		t.Fatalf("Set() error = %v", setErr)
	}

	ctx, err := eng.BuildProjectContext(program.Project, "app.drun")
	if err != nil {
		t.Fatalf("BuildProjectContext() error = %v", err)
	}
	if len(ctx.GetIncludedTasks()["shared.hello"]) != 1 {
		t.Errorf("cached include was not used, included tasks: %v", ctx.GetIncludedTasks())
	}
}
