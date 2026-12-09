package handlers

import "net/http"

const maxUploadMemory = 32 << 20

func parseMultipartForm(r *http.Request) error {
	return r.ParseMultipartForm(maxUploadMemory)
}
