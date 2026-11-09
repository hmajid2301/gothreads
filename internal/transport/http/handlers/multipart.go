package handlers

import "net/http"

// maxUploadMemory caps the in-memory portion of a multipart request. Any
// remainder is spilled to temporary files on disk by the standard library.
const maxUploadMemory = 32 << 20

// parseMultipartForm wraps the standard library's ParseMultipartForm using the
// shared upload memory limit.
func parseMultipartForm(r *http.Request) error {
	return r.ParseMultipartForm(maxUploadMemory)
}
