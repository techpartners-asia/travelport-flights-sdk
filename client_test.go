package flights

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func newTestClient(t *testing.T, h http.HandlerFunc) (*Client, *int32) {
	t.Helper()
	var tokenCalls int32
	mux := http.NewServeMux()
	mux.HandleFunc("/oauth/token", func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&tokenCalls, 1)
		if err := r.ParseForm(); err != nil || r.Form.Get("grant_type") != "password" || r.Form.Get("client_secret") != "s" {
			http.Error(w, "bad form", http.StatusBadRequest)
			return
		}
		_, _ = io.WriteString(w, `{"access_token":"tok","expires_in":3600}`)
	})
	mux.HandleFunc("/11/", h)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	c, err := New(Config{Username: "u", Password: "p", ClientID: "c", ClientSecret: "s", AccessGroup: "ag",
		BaseURL: srv.URL, AuthURL: srv.URL + "/oauth/token"})
	if err != nil {
		t.Fatal(err)
	}
	return c, &tokenCalls
}

func TestRequestShapeAndTokenCaching(t *testing.T) {
	var lastReq string
	c, tokenCalls := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" || r.Header.Get("XAUTH_TRAVELPORT_ACCESSGROUP") != "ag" ||
			r.Header.Get("Content-Version") != "11" {
			http.Error(w, "bad headers", http.StatusBadRequest)
			return
		}
		body, _ := io.ReadAll(r.Body)
		lastReq = r.Method + " " + r.URL.String() + " " + string(body)
		_, _ = io.WriteString(w, `{"CatalogProductOfferingsResponse":{"@type":"CatalogProductOfferingsResponse","transactionId":"tx1"}}`)
	})
	ctx := context.Background()
	got, err := c.Search(ctx, &CatalogProductOfferingsQueryRequest{Type: "CatalogProductOfferingsQueryRequest"})
	if err != nil || got.CatalogProductOfferingsResponse == nil || got.CatalogProductOfferingsResponse.TransactionId != "tx1" {
		t.Fatalf("search: %+v %v", got, err)
	}
	if want := `POST /11/air/catalog/search/catalogproductofferings {"@type":"CatalogProductOfferingsQueryRequest"}`; lastReq != want {
		t.Fatalf("got %q want %q", lastReq, want)
	}
	if _, err = c.DeleteRemarks(ctx, "wb 1", "RC", []string{"a", "b"}); err != nil {
		t.Fatal(err)
	}
	if want := "DELETE /11/air/book/remarks/reservationworkbench/wb%201/reservationcomments/RC/comments?CommentIds=a%2Cb "; lastReq != want {
		t.Fatalf("got %q want %q", lastReq, want)
	}
	if n := atomic.LoadInt32(tokenCalls); n != 1 {
		t.Fatalf("token fetched %d times, want 1", n)
	}
}

func TestAPIError(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusUnprocessableEntity)
	})
	_, err := c.GetReservation(context.Background(), "ABC123")
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("want APIError 422, got %v", err)
	}
}

func TestNewRequiresCredentials(t *testing.T) {
	if _, err := New(Config{}); err == nil {
		t.Fatal("want error for empty config")
	}
}
