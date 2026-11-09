// document-renderer exposes only bounded PDF rasterization, never extraction or storage.
package main

import (
	"log"
	"net/http"
	"share/backend/internal/document"
	"time"
)

func main() {
	server := &http.Server{Addr: ":8080", Handler: document.NewRenderer(nil).Handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 35 * time.Second, WriteTimeout: 35 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16 << 10}
	log.Fatal(server.ListenAndServe())
}
