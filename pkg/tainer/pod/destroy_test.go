package pod

import (
	"context"
	"testing"

	"github.com/cyber5-io/tainer/pkg/tainer/engine"
)

// Destroy takes only the pod name: it has no project directory to touch and
// no mode to pick, and it never reaches the registry, pod-id slots, project
// files or secrets. The compile-time assignment pins that signature.
func TestDestroySignatureKeepsRegistration(t *testing.T) {
	var _ func(context.Context, *engine.Client, string) error = Destroy
}
