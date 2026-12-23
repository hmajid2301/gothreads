package webbotauth

import "net/http"

// Wrap returns a RoundTripper that signs every request (including redirects) with s.
func (s *Signer) Wrap(next http.RoundTripper) http.RoundTripper {
	return &roundTripper{next: next, signer: s}
}

type roundTripper struct {
	next   http.RoundTripper
	signer *Signer
}

func (t *roundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	if err := t.signer.SignRequest(req); err != nil {
		return nil, err
	}
	return t.next.RoundTrip(req)
}
