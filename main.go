package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
)

func newClient() *kubernetes.Clientset {
	home, _ := os.UserHomeDir()
	kubeconfig := filepath.Join(home, ".kube", "config")

	config, err := clientcmd.BuildConfigFromFlags("", kubeconfig)
	if err != nil {
		log.Fatalf("loading kubeconfig: %v", err)
	}
	clientset, err := kubernetes.NewForConfig(config)
	if err != nil {
		log.Fatalf("creating client: %v", err)
	}
	return clientset
}

func isUnhealthy(p corev1.Pod) bool {
	for _, c := range p.Status.ContainerStatuses {

		if w := c.State.Waiting; w != nil &&
			w.Reason != "ContainerCreating" && w.Reason != "PodInitializing" {
			return true
		}

		if t := c.State.Terminated; t != nil && t.ExitCode != 0 {
			return true
		}

		if !c.Ready && c.RestartCount >= 1 {
			return true
		}

		if c.RestartCount >= 3 {
			return true
		}
	}
	return false
}

func getLogs(ctx context.Context, cs *kubernetes.Clientset, ns, pod, container string, previous bool) string {
	tail := int64(20)

	fetch := func(prev bool) (string, error) {
		req := cs.CoreV1().Pods(ns).GetLogs(pod, &corev1.PodLogOptions{
			Container: container,
			Previous:  prev,
			TailLines: &tail,
		})
		stream, err := req.Stream(ctx)
		if err != nil {
			return "", err
		}
		defer stream.Close()
		data, err := io.ReadAll(stream)
		return string(data), err
	}

	out, err := fetch(previous)
	if err != nil && previous {
		// previous run's logs can be unavailable; try the current one
		out, err = fetch(false)
	}
	if err != nil {
		return "(no logs available: " + err.Error() + ")"
	}
	if out == "" {
		return "(container printed nothing)"
	}
	return out
}
func report(ctx context.Context, cs *kubernetes.Clientset, p corev1.Pod) {
	fmt.Println(strings.Repeat("=", 60))
	fmt.Printf("POD: %s/%s  phase=%s\n", p.Namespace, p.Name, p.Status.Phase)

	for _, c := range p.Status.ContainerStatuses {
		fmt.Printf("\nContainer: %s  ready=%v  restarts=%d\n", c.Name, c.Ready, c.RestartCount)

		if w := c.State.Waiting; w != nil {
			fmt.Printf("  Waiting: %s %s\n", w.Reason, w.Message)
		}
		if t := c.LastTerminationState.Terminated; t != nil {
			fmt.Printf("  Last terminated: reason=%s exitCode=%d at %s\n",
				t.Reason, t.ExitCode, t.FinishedAt.Time.Format(time.RFC3339))
		}

		// Logs of the crashed run only exist if the container has restarted.
		fmt.Println("  Logs (previous run):")
		fmt.Println(getLogs(ctx, cs, p.Namespace, p.Name, c.Name, c.RestartCount > 0))
	}

	events, err := cs.CoreV1().Events(p.Namespace).List(ctx, metav1.ListOptions{
		FieldSelector: "involvedObject.name=" + p.Name,
	})
	if err != nil {
		fmt.Printf("\nEvents: error: %v\n", err)
		return
	}
	fmt.Println("\nEvents:")
	for _, e := range events.Items {
		fmt.Printf("  [%s] %s: %s\n", e.Type, e.Reason, e.Message)
	}
}

func main() {
	ctx := context.Background()
	cs := newClient()

	pods, err := cs.CoreV1().Pods("").List(ctx, metav1.ListOptions{})
	if err != nil {
		log.Fatalf("listing pods: %v", err)
	}

	found := 0
	for _, p := range pods.Items {
		if isUnhealthy(p) {
			found++
			report(ctx, cs, p)
		}
	}
	fmt.Printf("\n%d unhealthy pod(s) found out of %d\n", found, len(pods.Items))
}
