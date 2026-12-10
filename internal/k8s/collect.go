package k8s

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
)

func NewClient() (*kubernetes.Clientset, error) {
	home, _ := os.UserHomeDir()
	kubeconfig := filepath.Join(home, ".kube", "config")

	config, err := clientcmd.BuildConfigFromFlags("", kubeconfig)
	if err != nil {
		return nil, fmt.Errorf("loading kubeconfig: %w", err)
	}
	return kubernetes.NewForConfig(config)
}

func GetLogs(ctx context.Context, cs *kubernetes.Clientset, ns, pod, container string, previous bool) string {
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

	const kubeletMiss = "unable to retrieve container logs"

	out, err := fetch(previous)
	if previous && (err != nil || strings.HasPrefix(out, kubeletMiss)) {

		out, err = fetch(false)
	}
	if err == nil && strings.HasPrefix(out, kubeletMiss) {
		err = fmt.Errorf("kubelet could not return logs")
	}
	if err != nil {
		return "(no logs available: " + err.Error() + ")"
	}
	if out == "" {
		return "(container printed nothing)"
	}
	return out
}

func WarningEvents(ctx context.Context, cs *kubernetes.Clientset, ns, pod string) []string {
	events, err := cs.CoreV1().Events(ns).List(ctx, metav1.ListOptions{
		FieldSelector: "involvedObject.name=" + pod + ",type=Warning",
	})
	if err != nil {
		return []string{"(error listing events: " + err.Error() + ")"}
	}
	var out []string
	for _, e := range events.Items {
		out = append(out, fmt.Sprintf("%s: %s", e.Reason, e.Message))
	}
	return out
}

func Diagnose(ctx context.Context, cs *kubernetes.Clientset, ns, name string) (string, error) {
	p, err := cs.CoreV1().Pods(ns).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return "", err
	}

	var b strings.Builder
	fmt.Fprintf(&b, "POD: %s/%s phase=%s\n", p.Namespace, p.Name, p.Status.Phase)

	for _, c := range p.Status.ContainerStatuses {
		fmt.Fprintf(&b, "\nContainer %s ready=%v restarts=%d\n", c.Name, c.Ready, c.RestartCount)
		if w := c.State.Waiting; w != nil {
			fmt.Fprintf(&b, "  Waiting: %s\n", w.Reason)
		}
		if t := c.LastTerminationState.Terminated; t != nil {
			fmt.Fprintf(&b, "  Last terminated: reason=%s exitCode=%d\n", t.Reason, t.ExitCode)
		}
		fmt.Fprintf(&b, "  Logs:\n%s\n", GetLogs(ctx, cs, ns, name, c.Name, c.RestartCount > 0))
	}

	b.WriteString("\nWarning events:\n")
	for _, e := range WarningEvents(ctx, cs, ns, name) {
		fmt.Fprintf(&b, "  %s\n", e)
	}
	return b.String(), nil
}
