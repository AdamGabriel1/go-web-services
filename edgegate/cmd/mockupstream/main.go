// Mock de upstream para testes locais. Não faz parte do gateway.
package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"
	"sync/atomic"
	"time"
)

func main() {
	addr := flag.String("addr", ":9001", "endereço de escuta")
	name := flag.String("name", "upstream-1", "identificador na resposta")
	delay := flag.Duration("delay", 0, "atraso antes de responder")
	status := flag.Int("status", http.StatusOK, "status das respostas de negócio")
	flag.Parse()

	var healthy atomic.Bool
	healthy.Store(true)

	mux := http.NewServeMux()
	// GET /_mock/health?ok=0 simula upstream indisponível; ok=1 recupera.
	mux.HandleFunc("/_mock/health", func(w http.ResponseWriter, r *http.Request) {
		healthy.Store(r.URL.Query().Get("ok") != "0")
		fmt.Fprintf(w, "healthy=%v\n", healthy.Load())
	})
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		if !healthy.Load() {
			http.Error(w, "down", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(*delay):
		case <-r.Context().Done():
			return
		}
		w.WriteHeader(*status)
		fmt.Fprintf(w, "%s %s\n", *name, r.URL.Path)
	})

	log.Printf("mock %s em %s", *name, *addr)
	log.Fatal(http.ListenAndServe(*addr, mux))
}
