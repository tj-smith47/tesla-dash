package main

import (
	"compress/gzip"
	"mime"
	"net/http"
	"slices"
	"strings"
	"sync"
)

// packed are the kinds of answer sent compressed: the ones that can be long
// and are not compressed already, as map tiles, pictures and backups are.
var packed = []string{"application/json", "text/csv", "application/gpx+xml"}

// A writer takes most of a megabyte, and the page asks where the car is
// every few seconds.
var zips = sync.Pool{New: func() any {
	zip, _ := gzip.NewWriterLevel(nil, gzip.BestSpeed)
	return zip
}}

// compressed gzips the answers worth it for browsers that accept that.
func compressed(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			next.ServeHTTP(w, r)
			return
		}
		z := &zipWriter{ResponseWriter: w, accepted: acceptsGzip(r.Header.Get("Accept-Encoding"))}
		// Not deferred: after a panic the answer must stay visibly unfinished.
		next.ServeHTTP(z, r)
		if z.zip != nil {
			_ = z.zip.Close()
			zips.Put(z.zip)
		}
	})
}

// acceptsGzip reads an Accept-Encoding header.
func acceptsGzip(header string) bool {
	for part := range strings.SplitSeq(header, ",") {
		name, params, _ := strings.Cut(part, ";")
		if strings.EqualFold(strings.TrimSpace(name), "gzip") {
			q := strings.ReplaceAll(params, " ", "")
			return strings.Trim(strings.TrimPrefix(q, "q="), "0.") != "" || q == ""
		}
	}
	return false
}

// zipWriter decides when the headers go out, which is when the kind of
// answer is known.
type zipWriter struct {
	http.ResponseWriter
	accepted, sent bool
	zip            *gzip.Writer
}

func (z *zipWriter) WriteHeader(status int) {
	h := z.Header()
	kind, _, _ := mime.ParseMediaType(h.Get("Content-Type"))
	if !z.sent && status == http.StatusOK && h.Get("Content-Encoding") == "" && slices.Contains(packed, kind) {
		h.Add("Vary", "Accept-Encoding")
		if z.accepted {
			h.Set("Content-Encoding", "gzip")
			h.Del("Content-Length")
			h.Del("Accept-Ranges")
			z.zip = zips.Get().(*gzip.Writer)
			z.zip.Reset(z.ResponseWriter)
		}
	}
	z.sent = true
	z.ResponseWriter.WriteHeader(status)
}

func (z *zipWriter) Write(b []byte) (int, error) {
	if !z.sent {
		z.WriteHeader(http.StatusOK)
	}
	if z.zip != nil {
		return z.zip.Write(b)
	}
	return z.ResponseWriter.Write(b)
}

// FlushError sends what there is so far, for http.ResponseController.
func (z *zipWriter) FlushError() error {
	if z.zip != nil {
		if err := z.zip.Flush(); err != nil {
			return err
		}
	}
	return http.NewResponseController(z.ResponseWriter).Flush()
}

// Unwrap lets http.ResponseController reach the connection.
func (z *zipWriter) Unwrap() http.ResponseWriter { return z.ResponseWriter }
