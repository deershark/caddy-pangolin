package caddypangolin

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/caddyserver/caddy/v2/caddyconfig/caddyfile"
	"go.uber.org/zap"
)

func TestFetchPrivateHTTPResources(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/org/example/resources", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"success":true,"data":{"resources":[
			{"resourceId":2,"name":"Public Dunder","fullDomain":"duplicate.example.com","enabled":true,"mode":"http","targets":[
				{"targetId":20,"ip":"192.0.2.20","port":80,"enabled":true,"siteName":"Home","siteNiceId":"home"}
			]}
		],"pagination":{"total":1,"page":1,"pageSize":100}}}`)
	})
	mux.HandleFunc("/v1/resource/2/targets", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"success":true,"data":{"targets":[{"targetId":20,"ip":"192.0.2.20","port":80,"method":"http","enabled":true}]}}`)
	})
	mux.HandleFunc("/v1/org/example/private-resources", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("enabled") != "true" || r.URL.Query().Get("pageSize") != "100" || r.URL.Query().Get("page") != "1" {
			t.Errorf("unexpected private resource query: %s", r.URL.RawQuery)
		}
		fmt.Fprint(w, `{"success":true,"data":{"siteResources":[
			{"siteResourceId":11,"name":"App Private","mode":"http","scheme":"http","destination":"192.0.2.10","destinationPort":3000,"enabled":true,"alias":"app.example.com","fullDomain":"app.example.com","status":"approved","siteNames":["Home"],"siteNiceIds":["home"]},
			{"siteResourceId":12,"name":"Secure","mode":"http","scheme":"https","destination":"192.0.2.11","destinationPort":8443,"enabled":true,"fullDomain":"secure.example.com","status":"approved","siteNames":["Home"]},
			{"siteResourceId":13,"name":"Alias Only","mode":"http","scheme":"http","destination":"192.0.2.12","destinationPort":8080,"enabled":true,"alias":"alias.example.com","fullDomain":"","status":"approved"},
			{"siteResourceId":14,"name":"Disabled","mode":"http","scheme":"http","destination":"192.0.2.13","destinationPort":8080,"enabled":false,"fullDomain":"disabled.example.com","status":"approved"},
			{"siteResourceId":15,"name":"Host Mode","mode":"host","destination":"192.0.2.14","enabled":true,"fullDomain":"host.example.com"},
			{"siteResourceId":16,"name":"Pending","mode":"http","scheme":"http","destination":"192.0.2.15","destinationPort":8080,"enabled":true,"fullDomain":"pending.example.com","status":"pending"},
			{"siteResourceId":17,"name":"Remote Site","mode":"http","scheme":"http","destination":"192.0.2.16","destinationPort":8080,"enabled":true,"fullDomain":"remote.example.com","status":"approved","siteNames":["Other"]},
			{"siteResourceId":18,"name":"Duplicate","mode":"http","scheme":"http","destination":"192.0.2.10","destinationPort":3000,"enabled":true,"fullDomain":"duplicate.example.com","status":"approved"}
		],"pagination":{"total":8,"page":1,"pageSize":100}}}`)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	p := newPoller(Config{
		Endpoint:         srv.URL,
		APIKey:           "id.secret",
		OrgID:            "example",
		Refresh:          time.Hour,
		Sites:            []string{"Home"},
		PrivateResources: true,
	}, zap.NewNop())
	snap, err := p.fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	if e, ok := snap.lookup("app.example.com"); !ok || len(e.Backends) != 1 || e.Backends[0].Dial != "192.0.2.10:3000" || e.Backends[0].HTTPS || e.Remote {
		t.Fatalf("private http resource = %+v, ok=%v", e, ok)
	}
	if e, ok := snap.lookup("secure.example.com"); !ok || len(e.Backends) != 1 || e.Backends[0].Dial != "192.0.2.11:8443" || !e.Backends[0].HTTPS {
		t.Fatalf("private https resource = %+v, ok=%v", e, ok)
	}
	if e, ok := snap.lookup("alias.example.com"); !ok || len(e.Backends) != 1 || e.Backends[0].Dial != "192.0.2.12:8080" {
		t.Fatalf("private alias fallback = %+v, ok=%v", e, ok)
	}
	for _, host := range []string{"disabled.example.com", "host.example.com", "pending.example.com"} {
		if e, ok := snap.lookup(host); ok {
			t.Fatalf("%s should not be mapped: %+v", host, e)
		}
	}
	if e, ok := snap.lookup("remote.example.com"); !ok || !e.Remote || len(e.Backends) != 0 {
		t.Fatalf("private remote-site resource = %+v, ok=%v", e, ok)
	}
	if e, ok := snap.lookup("duplicate.example.com"); !ok || len(e.Backends) != 1 || e.Backends[0].Dial != "192.0.2.20:80" {
		t.Fatalf("public resource should win duplicate host: %+v, ok=%v", e, ok)
	}
}

func TestPrivateResourcesDisabledByDefault(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	var privateCalls atomic.Int64
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/org/example/resources", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"success":true,"data":{"resources":[],"pagination":{"total":0,"page":1,"pageSize":100}}}`)
	})
	mux.HandleFunc("/v1/org/example/private-resources", func(w http.ResponseWriter, _ *http.Request) {
		privateCalls.Add(1)
		fmt.Fprint(w, `{"success":true,"data":{"siteResources":[],"pagination":{"total":0,"page":1,"pageSize":100}}}`)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	p := newPoller(Config{Endpoint: srv.URL, APIKey: "id.secret", OrgID: "example", Refresh: time.Hour}, zap.NewNop())
	if _, err := p.fetch(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := privateCalls.Load(); got != 0 {
		t.Fatalf("private resources endpoint called %d times without opt-in", got)
	}
}

func TestPrivateResourceFetchFailureKeepsPublicResources(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/org/example/resources", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"success":true,"data":{"resources":[
			{"resourceId":1,"name":"Public","fullDomain":"public.example.com","enabled":true,"mode":"http","targets":[
				{"targetId":10,"ip":"192.0.2.21","port":80,"enabled":true,"siteName":"Home"}
			]}
		],"pagination":{"total":1,"page":1,"pageSize":100}}}`)
	})
	mux.HandleFunc("/v1/resource/1/targets", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"success":true,"data":{"targets":[{"targetId":10,"ip":"192.0.2.21","port":80,"method":"http","enabled":true}]}}`)
	})
	mux.HandleFunc("/v1/org/example/private-resources", func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"success":false,"message":"forbidden"}`, http.StatusForbidden)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	p := newPoller(Config{Endpoint: srv.URL, APIKey: "id.secret", OrgID: "example", Refresh: time.Hour, PrivateResources: true}, zap.NewNop())
	snap, err := p.fetch(context.Background())
	if err != nil {
		t.Fatalf("private fetch failure should not fail public refresh: %v", err)
	}
	if e, ok := snap.lookup("public.example.com"); !ok || len(e.Backends) != 1 || e.Backends[0].Dial != "192.0.2.21:80" {
		t.Fatalf("public resource missing after private fetch failure: %+v ok=%v", e, ok)
	}
}

func TestPrivateResourcesConfigOption(t *testing.T) {
	d := caddyfile.NewTestDispenser(`pangolin {
		endpoint https://pangolin.example.com
		api_key id.secret
		org_id example
		private_resources
	}`)
	var m ModuleConfig
	if err := m.unmarshalCaddyfile(d); err != nil {
		t.Fatal(err)
	}
	if !m.PrivateResources {
		t.Fatal("private_resources option was not parsed")
	}
	cfg, err := m.resolvedConfig()
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.PrivateResources {
		t.Fatal("private_resources option was not copied to resolved config")
	}
	base := Config{Endpoint: "https://pangolin.example.com", APIKey: "id.secret", OrgID: "example"}
	withPrivate := base
	withPrivate.PrivateResources = true
	if base.key() == withPrivate.key() || base.dataKey() == withPrivate.dataKey() {
		t.Fatal("private_resources should isolate pollers and caches")
	}
}
