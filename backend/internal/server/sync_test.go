package server

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/darkflare/backend/internal/config"
	"github.com/darkflare/backend/internal/store"
	"github.com/gin-gonic/gin"
)

func TestSyncFromAnyStartTime(t *testing.T) {
	gin.SetMode(gin.TestMode)
	st, err := store.Open(t.TempDir() + "/darkflare.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(); err != nil {
		t.Fatal(err)
	}
	srv := New(st, config.Config{})
	created := postJSON(t, srv, "/api/v1/applications", `{"name":"edge","type":"web_server","subtype":"nginx"}`)
	if created.Code != http.StatusCreated {
		t.Fatalf("create=%d %s", created.Code, created.Body.String())
	}
	var createdBody struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &createdBody); err != nil {
		t.Fatal(err)
	}
	id := createdBody.Data.ID

	saved := putJSON(t, srv, "/api/v1/applications/"+id+"/sync", `{"from":"2015-05-17T08:00:00Z"}`)
	if saved.Code != http.StatusOK {
		t.Fatalf("put=%d %s", saved.Code, saved.Body.String())
	}
	var body struct {
		Data struct {
			From string `json:"from"`
		} `json:"data"`
	}
	if err := json.Unmarshal(saved.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Data.From == "" || body.Data.From[:10] != "2015-05-17" {
		t.Fatalf("from=%q", body.Data.From)
	}

	cleared := putJSON(t, srv, "/api/v1/applications/"+id+"/sync", `{"from":"all"}`)
	if cleared.Code != http.StatusOK {
		t.Fatalf("clear=%d %s", cleared.Code, cleared.Body.String())
	}
	var clearedBody struct {
		Data struct {
			From *string `json:"from"`
		} `json:"data"`
	}
	if err := json.Unmarshal(cleared.Body.Bytes(), &clearedBody); err != nil {
		t.Fatal(err)
	}
	if clearedBody.Data.From != nil {
		t.Fatalf("expected unbounded, from=%q", *clearedBody.Data.From)
	}

	tooFast := putJSON(t, srv, "/api/v1/applications/"+id+"/sync", `{"frequency":60}`)
	if tooFast.Code != http.StatusBadRequest {
		t.Fatalf("too fast=%d %s", tooFast.Code, tooFast.Body.String())
	}
	tooSlow := putJSON(t, srv, "/api/v1/applications/"+id+"/sync", `{"frequency":86401}`)
	if tooSlow.Code != http.StatusBadRequest {
		t.Fatalf("too slow=%d %s", tooSlow.Code, tooSlow.Body.String())
	}
	freq := putJSON(t, srv, "/api/v1/applications/"+id+"/sync", `{"frequency":600}`)
	if freq.Code != http.StatusOK {
		t.Fatalf("freq=%d %s", freq.Code, freq.Body.String())
	}
	var freqBody struct {
		Data struct {
			Frequency int `json:"frequency"`
		} `json:"data"`
	}
	if err := json.Unmarshal(freq.Body.Bytes(), &freqBody); err != nil {
		t.Fatal(err)
	}
	if freqBody.Data.Frequency != 600 {
		t.Fatalf("frequency=%d", freqBody.Data.Frequency)
	}
}
