package main

import (
	"fmt"
	"log"
	"net/http"

	"github.com/esha21101/KubeSage/internal/k8s"
	"github.com/esha21101/KubeSage/internal/webhook"
)

func main() {
	cs, err := k8s.NewClient()
	if err != nil {
		log.Fatalf("k8s client: %v", err)
	}

	mux := http.NewServeMux()
	mux.Handle("/webhook", &webhook.Handler{Client: cs})
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintln(w, "ok")
	})

	addr := ":8080"
	log.Printf("KubeSage listening on %s", addr)
	log.Fatal(http.ListenAndServe(addr, mux))
}
