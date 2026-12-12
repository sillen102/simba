package simbaOpenapi

import (
	"fmt"
	"net/http"
)

// SwaggerUIDocsHandler returns a handler that serves the API documentation using Swagger UI.
func SwaggerUIDocsHandler(params DocsParams) http.HandlerFunc {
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
				<link rel="stylesheet" href="https://cdn.jsdelivr.net/npm/swagger-ui-dist@5/swagger-ui.css" />
			  </head>
			  <body>
				<div id="swagger-ui"></div>
				<script src="https://cdn.jsdelivr.net/npm/swagger-ui-dist@5/swagger-ui-bundle.js" crossorigin></script>
				<script>
				  window.onload = () => {
					window.ui = SwaggerUIBundle({ url: %q, dom_id: '#swagger-ui' });
				  };
				</script>
			  </body>
			</html>`, params.ServiceName, params.OpenAPIPath,
		)
	}
}
