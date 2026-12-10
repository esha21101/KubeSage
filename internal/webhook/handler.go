package webhook

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"time"

	"github.com/esha21101/KubeSage/internal/k8s"
	"k8s.io/client-go/kubernetes"
)

type AlertmanagerPayload struct {
	Status string  `json:"status"`
	Alerts []Alert `json:"alerts"`
}

type Alert struct {
	Status      string            `json:"status"`
	Labels      map[string]string `json:"labels"`
	Annotations map[string]string `json:"annotations"`
}

type Handler struct {
	Client *kubernetes.Clientset
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	log.Printf("webhook request: %s %s", r.Method, r.URL.Path)
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}

	var payload AlertmanagerPayload
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		http.Error(w, "bad JSON: "+err.Error(), http.StatusBadRequest)
		return
	}

	w.WriteHeader(http.StatusAccepted)

	for _, a := range payload.Alerts {
		if a.Status != "firing" {
			continue
		}
		ns, pod := a.Labels["namespace"], a.Labels["pod"]
		if ns == "" || pod == "" {
			log.Printf("alert %q has no namespace/pod label, skipping", a.Labels["alertname"])
			continue
		}
		log.Printf("starting investigation of %s/%s", ns, pod)
		go h.investigate(ns, pod, a.Labels["alertname"])
		go h.investigate(ns, pod, a.Labels["alertname"])
	}
}

func (h *Handler) investigate(ns, pod, alertname string) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	report, err := k8s.Diagnose(ctx, h.Client, ns, pod)
	if err != nil {
		log.Printf("diagnose %s/%s: %v", ns, pod, err)
		return
	}
	log.Printf("ALERT %s on %s/%s\n%s", alertname, ns, pod, report)
}
