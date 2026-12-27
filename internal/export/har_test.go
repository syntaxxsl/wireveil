package export

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"wireveil/internal/transaction"
)

func TestExportHARSchema(t *testing.T) {
	tx := &transaction.Transaction{
		ID:              "t1",
		Timestamp:       time.Now().UTC(),
		Method:          "GET",
		URL:             "http://example.com/x",
		Host:            "example.com",
		Path:            "/x",
		StatusCode:      200,
		Duration:        12 * time.Millisecond,
		RequestHeaders:  map[string][]string{"Accept": {"*/*"}},
		ResponseHeaders: map[string][]string{"Content-Type": {"text/plain"}},
		ResponseBody:    []byte("hello"),
	}
	name, err := ExportHAR([]*transaction.Transaction{tx})
	if err != nil {
		t.Fatalf("ExportHAR: %v", err)
	}
	defer os.Remove(name)

	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Log struct {
			Version string `json:"version"`
			Creator struct {
				Name string `json:"name"`
			} `json:"creator"`
			Entries []struct {
				StartedDateTime string `json:"startedDateTime"`
				Time            int64  `json:"time"`
				Request         struct {
					Method string `json:"method"`
					URL    string `json:"url"`
				} `json:"request"`
				Response struct {
					Status int `json:"status"`
				} `json:"response"`
				Timings struct {
					Wait int `json:"wait"`
				} `json:"timings"`
			} `json:"entries"`
		} `json:"log"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if doc.Log.Version != "1.2" {
		t.Fatalf("version = %s", doc.Log.Version)
	}
	if doc.Log.Creator.Name != "WireVeil" {
		t.Fatalf("creator = %s", doc.Log.Creator.Name)
	}
	if len(doc.Log.Entries) != 1 {
		t.Fatalf("entries = %d", len(doc.Log.Entries))
	}
	e := doc.Log.Entries[0]
	if e.Request.Method != "GET" || e.Response.Status != 200 {
		t.Fatalf("entry mismatch: %+v", e)
	}
	if e.StartedDateTime == "" || e.Time == 0 {
		t.Fatal("missing timing/datetime")
	}
}
