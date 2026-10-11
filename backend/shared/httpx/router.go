package httpx

import (
	"net/http"
	"strings"
)

// Router keeps ServeMux routing semantics while returning the API error envelope
// for unknown routes and unsupported methods instead of net/http plain text.
type Router struct{ mux *http.ServeMux }

func NewRouter() *Router { return &Router{mux: http.NewServeMux()} }

func (r *Router) Handle(pattern string, handler http.Handler) { r.mux.Handle(pattern, handler) }
func (r *Router) HandleFunc(pattern string, handler http.HandlerFunc) {
	r.mux.HandleFunc(pattern, handler)
}

func (r *Router) ServeHTTP(w http.ResponseWriter, request *http.Request) {
	_, pattern := r.mux.Handler(request)
	observeRoute(request, pattern)
	if pattern != "" {
		r.mux.ServeHTTP(w, request)
		return
	}
	var allowed []string
	for _, method := range []string{"GET", "HEAD", "POST", "PUT", "DELETE", "PATCH", "OPTIONS"} {
		candidate := request.Clone(request.Context())
		candidate.Method = method
		if _, match := r.mux.Handler(candidate); match != "" {
			allowed = append(allowed, method)
		}
	}
	if len(allowed) > 0 {
		w.Header().Set("Allow", strings.Join(allowed, ", "))
		WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	WriteError(w, http.StatusNotFound, "route not found")
}
