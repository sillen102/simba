package simba

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
)

type BenchPaging struct {
	Page int `query:"page" default:"1"`
	Size int `query:"size" default:"20"`
}

type benchParams struct {
	BenchPaging
	ID        uuid.UUID `path:"id"`
	Tags      []string  `query:"tags"`
	Sort      string    `query:"sort" default:"asc"`
	Since     time.Time `query:"since"`
	Active    *bool     `query:"active" default:"true"`
	RequestID string    `header:"X-Request-Id"`
	Session   string    `cookie:"session"`
}

type benchBody struct {
	Name    string   `json:"name"`
	Age     int      `json:"age" default:"42"`
	Active  bool     `json:"active" default:"true"`
	Score   float64  `json:"score" default:"99.5"`
	Status  *string  `json:"status" default:"pending"`
	Roles   []string `json:"roles" default:"user,viewer"`
	Comment string   `json:"comment"`
}

func BenchmarkParseAndValidateParams(b *testing.B) {
	r := httptest.NewRequest(http.MethodGet, "/items/0b9e2d4e-7c1f-4d6a-9a43-1f0d3c2b5e61?tags=a,b,c&since=2024-01-02T03:04:05Z&page=3", nil)
	r.SetPathValue("id", "0b9e2d4e-7c1f-4d6a-9a43-1f0d3c2b5e61")
	r.Header.Set("X-Request-Id", "req-123")
	r.AddCookie(&http.Cookie{Name: "session", Value: "abc"})

	if _, err := ParseAndValidateParams[benchParams](r); err != nil {
		b.Fatal(err)
	}

	b.ReportAllocs()
	for b.Loop() {
		if _, err := ParseAndValidateParams[benchParams](r); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkSetDefaultsFromTags(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		body := &benchBody{Name: "x"}
		setDefaultsFromTags(body)
	}
}
