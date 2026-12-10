package store

import (
	"path/filepath"
	"testing"
)

func TestSaveParserArtifacts(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "darkflare.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(); err != nil {
		t.Fatal(err)
	}
	app, err := st.CreateApplication(Application{Name: "a", Type: "web_server", Subtype: "nginx"}, Connector{})
	if err != nil {
		t.Fatal(err)
	}
	g, p, run, err := st.SaveParserArtifacts(app.ID, "Line ::= [a-z]+", "package p", 99.9, []string{"abc"})
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := st.GetApplication(app.ID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.ActiveGrammarID != g.ID || loaded.ActiveParserID != p.ID || run.ParserID != p.ID {
		t.Fatalf("%+v %+v %+v", loaded, g, p)
	}
}
