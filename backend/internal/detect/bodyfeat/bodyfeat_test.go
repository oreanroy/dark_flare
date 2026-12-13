package bodyfeat

import "testing"

func TestIndicatorsNeverReturnBody(t *testing.T) {
	body := `{"password":"secret","email":"a@b.com","card":"4111 1111 1111 1111","union select 1"}`
	got := Indicators(body)
	for _, k := range []string{"body", "request_body", "password", "email"} {
		if _, ok := got[k]; ok {
			t.Fatalf("leaked %s: %+v", k, got)
		}
	}
	if got["body_sql_kw"] == "0" || got["pii_email"] != "1" || got["pii_card"] != "1" {
		t.Fatalf("%+v", got)
	}
}

func TestStripBodyFields(t *testing.T) {
	meta := map[string]string{"request_body": `{"a":1}`, "endpoint": "/login"}
	feats := FromMetadata(meta)
	if feats["body_bytes"] == "" {
		t.Fatalf("%+v", feats)
	}
	StripBodyFields(meta)
	if _, ok := meta["request_body"]; ok {
		t.Fatal("body should be stripped")
	}
	if meta["endpoint"] != "/login" {
		t.Fatalf("%+v", meta)
	}
}
