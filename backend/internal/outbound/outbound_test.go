package outbound

import "testing"

func TestCheckShape(t *testing.T) {
	ok := []string{
		"http://127.0.0.1:8080/mcp",
		"https://grafana.example/mcp",
		"http://localhost/mcp",
	}
	for _, raw := range ok {
		if err := CheckShape(raw); err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
	}
	blocked := []string{
		"file:///etc/passwd",
		"http://169.254.169.254/latest",
		"http://10.1.2.3/mcp",
		"http://192.168.1.20/mcp",
		"http://user:pass@example.com/mcp",
		"http://0.0.0.0/",
	}
	for _, raw := range blocked {
		if err := CheckShape(raw); err == nil {
			t.Fatalf("%s was accepted", raw)
		}
	}
}
