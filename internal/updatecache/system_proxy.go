package updatecache

import (
	"net/http"
	"net/url"
	"sync/atomic"
)

type proxyResolver func(*http.Request) (*url.URL, error)

var (
	customSystemProxyFunc atomic.Pointer[proxyResolver]
	systemProxyGen        atomic.Uint64
)

// SetSystemProxyFunc installs a platform-specific system proxy resolver for
// update checks and downloads. Desktop applications inject mygo/netproxy.Proxy
// from cmd/deskpeer so headless packages (internal/updatecache, cmd/deskpeer-agent)
// never pull in github.com/ebitengine/purego (whose cgo_import_dynamic turns
// CGO_ENABLED=0 Linux binaries into glibc dynamic ELFs that fail on OpenWrt/musl).
// Passing nil restores http.ProxyFromEnvironment. Existing cached proxy lookups
// are invalidated immediately via systemProxyGen.
func SetSystemProxyFunc(fn func(*http.Request) (*url.URL, error)) {
	if fn == nil {
		customSystemProxyFunc.Store(nil)
	} else {
		r := proxyResolver(fn)
		customSystemProxyFunc.Store(&r)
	}
	systemProxyGen.Add(1)
}

func currentSystemProxyGen() uint64 {
	return systemProxyGen.Load()
}

func resolveSystemProxy(req *http.Request) (*url.URL, error) {
	if fn := customSystemProxyFunc.Load(); fn != nil && *fn != nil {
		return (*fn)(req)
	}
	return http.ProxyFromEnvironment(req)
}
