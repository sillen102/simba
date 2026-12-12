package simbaOpenapi

import (
	"fmt"
	"html"
	"net/http"
)

// RedocDocsHandler returns a handler that serves the API documentation using Redoc.
func RedocDocsHandler(params DocsParams) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = fmt.Fprintf(w, `
			<!doctype html>
			<html>
			  <head>
				<title>%s - API Reference</title>
				<meta charset="utf-8" />
				<meta
				  name="viewport"
				  content="width=device-width, initial-scale=1" />
			  </head>
			  <body>
				<redoc spec-url="%s"></redoc>
				<script type="module" src="https://cdn.jsdelivr.net/npm/redoc@3/bundles/redoc.standalone.js"></script>
			  </body>
			</html>`, params.ServiceName, html.EscapeString(params.OpenAPIPath),
		)
	}
}
