package anomaly_rules

import "testing"

func TestPacksCompileAndUniqueNames(t *testing.T) {
	packs := map[string][]Rule{
		"web_server":      For("web_server", "nginx"),
		"web_application": For("web_application", ""),
		"api_gateway":     For("api_gateway", ""),
		"database":        For("database", "postgres"),
		"redis":           For("database", "redis"),
	}
	if len(packs["web_server"]) == 0 || len(packs["web_application"]) == 0 || len(packs["api_gateway"]) == 0 || len(packs["database"]) == 0 || len(packs["redis"]) == 0 {
		t.Fatalf("empty pack: %#v", map[string]int{
			"web_server": len(packs["web_server"]), "web_application": len(packs["web_application"]),
			"api_gateway": len(packs["api_gateway"]), "database": len(packs["database"]), "redis": len(packs["redis"]),
		})
	}
	for name, pack := range packs {
		seen := map[string]bool{}
		for _, r := range pack {
			if r.Source != SourceBuiltin || !r.Enabled {
				t.Fatalf("%s %s source/enabled", name, r.Name)
			}
			if seen[r.Name] {
				t.Fatalf("duplicate %s %s", name, r.Name)
			}
			seen[r.Name] = true
			if _, err := Compile(r, nil); err != nil {
				t.Fatalf("%s %s: %v", name, r.Name, err)
			}
		}
	}
}

func TestForUnknownTypeEmpty(t *testing.T) {
	if got := For("infra", ""); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
}
