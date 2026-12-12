# KubeSage

AI-assisted Kubernetes incident triage, written in Go.

When a pod starts crash-looping, KubeSage receives the alert, collects the evidence an on-call engineer would gather by hand (container status, previous-run logs, warning events), and asks an LLM (Gemini) for a likely root cause and a suggested fix.

> **Status: work in progress.** This README describes what works today and what is planned. See [Roadmap](#roadmap).

## How it works

```
Alertmanager (or curl)
        |  POST /webhook  (Alertmanager JSON)
        v
   KubeSage (Go HTTP server)
        |
        |-- Kubernetes API (client-go, read-only calls)
        |       container status, restart count, last termination reason,
        |       previous-run logs, Warning events
        v
   Evidence report (text)
        |
        v
   Gemini REST API  -->  summary, root cause, confidence, fix, kubectl checks
        |
        v
   Server log (falls back to raw evidence if the LLM call fails)
```

## What works today

- HTTP server with `/webhook` (receives Alertmanager-format alerts) and `/healthz`.
- Parses firing alerts and reads the `namespace` and `pod` labels.
- Collects, per container: ready state, restart count, waiting reason (for example `CrashLoopBackOff`), last termination reason and exit code.
- Fetches the last 20 log lines of the previous container run, with a fallback to the current run when the kubelet cannot return old logs.
- Fetches **Warning** events only, to remove noise such as repeated `Pulled` events.
- Sends the evidence to the Gemini REST API (plain `net/http`, no SDK) and prints the diagnosis.
- If the LLM call fails, the raw evidence is still logged.
- Each investigation runs in its own goroutine with a 30 second timeout, so the webhook replies `202 Accepted` immediately.

## Project structure

```
KubeSage/
├── main.go                   # starts the HTTP server
├── internal/
│   ├── k8s/collect.go        # client-go: logs, events, pod diagnosis
│   ├── webhook/handler.go    # Alertmanager webhook handler
│   └── llm/gemini.go         # Gemini REST client
├── testdata/alert.json       # sample alert payload
├── go.mod
└── .gitignore
```

## Getting started

### Prerequisites

- Go 1.22 or newer
- Docker Desktop
- [kind](https://kind.sigs.k8s.io/) and `kubectl`
- A Gemini API key from [Google AI Studio](https://aistudio.google.com/)

### Setup

```bash
# 1. Create a local cluster
kind create cluster --name kubesage

# 2. Create two intentionally broken pods
kubectl create deployment crashy --image=busybox -- sh -c "exit 1"
kubectl create deployment loud --image=busybox -- sh -c "echo 'FATAL: DATABASE_URL is not set'; exit 1"

# 3. Add your API key (this file is git-ignored)
echo GEMINI_API_KEY=your-key-here > .env

# 4. Run
go run .
```

### Try it

Get the pod name with `kubectl get pods`, put it in `testdata/alert.json`, then in a second terminal:

```bash
curl -X POST http://localhost:8080/webhook \
  -H "Content-Type: application/json" \
  -d @testdata/alert.json
```

The server terminal prints the evidence report followed by the diagnosis.

Example evidence for the `loud` pod:

```
POD: default/loud-748bdbc777-d2gmz phase=Running

Container busybox ready=false restarts=10
  Waiting: CrashLoopBackOff
  Last terminated: reason=Error exitCode=1
  Logs:
FATAL: DATABASE_URL is not set

Warning events:
  BackOff: Back-off restarting failed container busybox in pod ...
```

## Design decisions

- **Health checks use container state, not just restart count.** My first version flagged every pod with `RestartCount > 0`, which marked all 11 pods in a fresh kind cluster as unhealthy (they had restarted once when Docker woke up). Checking waiting reasons, readiness, and repeated restarts reduced this to the 2 genuinely broken pods.
- **Handle kubelet edge cases.** The kubelet can answer "success" with the text `unable to retrieve container logs...` as the log body. The code treats that as a failure and retries with the current container's logs.
- **Warning events only.** Fewer tokens sent to the LLM and a clearer signal.
- **Fail soft.** If Gemini is down or rate-limited, engineers still receive the raw evidence.
- **Plain REST instead of an SDK.** Keeps dependencies small and the binary easy to build on low-memory machines, and makes the request and response format explicit.
- **Read-only access.** The tool only reads pods, logs, and events.
- **Secrets stay out of git.** The API key is loaded from `.env`, which is git-ignored.

## Limitations

- Crash-looping pods are timing-dependent: logs of the previous run can occasionally be unavailable between restarts.
- Evidence is gathered up front. The LLM cannot yet choose what to fetch.
- Output goes to the server log only (no Slack/Discord yet).
- Only the first 20 log lines per container are sent, and logs are not yet redacted for secrets before being sent to the LLM.
- Uses the local kubeconfig, so it has not yet been run inside a cluster.
- No automated tests yet.

## Roadmap

- [x] List pods and read container status with client-go
- [x] Detect unhealthy pods, collect previous logs and Warning events
- [x] Alertmanager-compatible webhook server
- [x] Gemini root-cause analysis (REST)
- [ ] Redact secrets from logs before sending them to the LLM
- [ ] Gemini function calling so the model chooses which evidence to fetch
- [ ] Prometheus and Grafana with real alert rules (CrashLoopBackOff, SLO burn rate)
- [ ] Run inside the cluster with a read-only ServiceAccount (least-privilege RBAC) and a Dockerfile
- [ ] Terraform and Argo CD to provision the whole environment
- [ ] Slack/Discord notifications
- [ ] Unit tests and GitHub Actions CI

## Tech

Go, client-go, Kubernetes (kind), Docker, Gemini API

## License

Not yet specified.
