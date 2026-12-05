// Command pollbox serves the poll API. POLLBOX_ADDR sets the address,
// 127.0.0.1:8080 by default.
package main

import (
	"log"
	"net/http"
	"os"
	"time"

	"example.com/pollbox/internal/application"
	"example.com/pollbox/internal/infrastructure/ids"
	"example.com/pollbox/internal/infrastructure/memstore"
	"example.com/pollbox/internal/interface/httpapi"
)

func main() {
	addr := os.Getenv("POLLBOX_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	polls := application.Polls{Store: memstore.New(), NewID: ids.New}
	server := &http.Server{
		Addr:              addr,
		Handler:           httpapi.New(polls),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
	}
	log.Printf("pollbox: listening on %s", addr)
	log.Fatal(server.ListenAndServe())
}
