package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"frpc-go/internal/model"
	"frpc-go/internal/store"
)

type httpRecordTransport func(*http.Request) (int, string)

func (f httpRecordTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	status, body := f(req)
	return &http.Response{
		StatusCode: status,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(body)),
	}, nil
}

type mockCloudflareRecord struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Type    string `json:"type"`
	Content string `json:"content"`
	Proxied bool   `json:"proxied"`
	Comment string `json:"comment"`
}

func TestDomainRecordEndpoints(t *testing.T) {
	const zoneID = "0123456789abcdef0123456789abcdef"
	managedID := strings.Repeat("a", 32)
	createdID := strings.Repeat("d", 32)
	data := store.New()
	call := domainRequests(t, data)

	var domain model.Domain
	call("POST", "domains", `{"provider":"cloudflare","name":"example.com","zoneId":"`+zoneID+`","apiToken":"private-test-token"}`, http.StatusCreated, &domain)

	records := []mockCloudflareRecord{{
		ID: managedID, Name: "app.example.com", Type: "A", Content: "192.0.2.1",
		Comment: "frpc-go:" + domain.ID,
	}}
	original := http.DefaultTransport
	http.DefaultTransport = httpRecordTransport(func(req *http.Request) (int, string) {
		base := "/client/v4/zones/" + zoneID + "/dns_records"
		encode := func(result any) string {
			payload, err := json.Marshal(map[string]any{"success": true, "result": result})
			if err != nil {
				t.Fatal(err)
			}
			return string(payload)
		}
		switch {
		case req.Method == http.MethodGet && req.URL.Path == base:
			return http.StatusOK, encode(records)
		case req.Method == http.MethodGet && strings.HasPrefix(req.URL.Path, base+"/"):
			id := strings.TrimPrefix(req.URL.Path, base+"/")
			for _, item := range records {
				if item.ID == id {
					return http.StatusOK, encode(item)
				}
			}
			return http.StatusNotFound, `{"success":false}`
		case req.Method == http.MethodPost && req.URL.Path == base:
			var input mockCloudflareRecord
			if err := json.NewDecoder(req.Body).Decode(&input); err != nil {
				t.Fatal(err)
			}
			if input.Name != "www.example.com" || input.Type != "A" || input.Content != "198.51.100.2" {
				t.Fatalf("unexpected create input: %+v", input)
			}
			created := mockCloudflareRecord{
				ID: createdID, Name: input.Name, Type: input.Type,
				Content: input.Content, Proxied: input.Proxied, Comment: input.Comment,
			}
			records = append(records, created)
			return http.StatusOK, encode(created)
		case req.Method == http.MethodPatch && strings.HasPrefix(req.URL.Path, base+"/"):
			id := strings.TrimPrefix(req.URL.Path, base+"/")
			var input mockCloudflareRecord
			if err := json.NewDecoder(req.Body).Decode(&input); err != nil {
				t.Fatal(err)
			}
			for index := range records {
				if records[index].ID != id {
					continue
				}
				records[index].Name = input.Name
				records[index].Type = input.Type
				records[index].Content = input.Content
				records[index].Proxied = input.Proxied
				return http.StatusOK, encode(records[index])
			}
			return http.StatusNotFound, `{"success":false}`
		case req.Method == http.MethodDelete && strings.HasPrefix(req.URL.Path, base+"/"):
			id := strings.TrimPrefix(req.URL.Path, base+"/")
			for index := range records {
				if records[index].ID == id {
					records = append(records[:index], records[index+1:]...)
					return http.StatusOK, encode(map[string]string{"id": id})
				}
			}
			return http.StatusNotFound, `{"success":false}`
		default:
			t.Fatalf("unexpected Cloudflare request %s %s", req.Method, req.URL)
			return http.StatusNotFound, `{"success":false}`
		}
	})
	t.Cleanup(func() { http.DefaultTransport = original })

	var listed []struct {
		ID      string `json:"id"`
		Name    string `json:"name"`
		Type    string `json:"type"`
		Managed bool   `json:"managed"`
	}
	call("GET", "domains/"+domain.ID+"/records", "", http.StatusOK, &listed)
	if len(listed) != 1 || listed[0].ID != managedID || !listed[0].Managed || listed[0].Type != "A" {
		t.Fatalf("listed records = %+v", listed)
	}

	var created struct {
		ID       string `json:"id"`
		DomainID string `json:"domainId"`
		Name     string `json:"name"`
		Managed  bool   `json:"managed"`
	}
	call("POST", "domains/"+domain.ID+"/records",
		`{"name":"www","type":"A","content":"198.51.100.2","proxied":false}`,
		http.StatusCreated, &created)
	if created.ID != createdID || created.DomainID != domain.ID || created.Name != "www.example.com" || created.Managed {
		t.Fatalf("created record = %+v", created)
	}

	var updated struct {
		ID      string `json:"id"`
		Content string `json:"content"`
		Managed bool   `json:"managed"`
	}
	call("PUT", "domains/"+domain.ID+"/records/"+createdID,
		`{"name":"www","type":"A","content":"198.51.100.3","proxied":false}`,
		http.StatusOK, &updated)
	if updated.ID != createdID || updated.Content != "198.51.100.3" || updated.Managed {
		t.Fatalf("updated record = %+v", updated)
	}

	call("DELETE", "domains/"+domain.ID+"/records/"+createdID, "", http.StatusNoContent, nil)
	call("DELETE", "domains/"+domain.ID+"/records/"+createdID, "", http.StatusNotFound, nil)
	call("DELETE", "domains/"+domain.ID+"/records/"+managedID, "", http.StatusConflict, nil)
	call("POST", "domains/"+domain.ID+"/records",
		`{"name":"txt","type":"TXT","content":"value"}`, http.StatusBadRequest, nil)
	call("GET", "domains/missing/records", "", http.StatusNotFound, nil)
}
