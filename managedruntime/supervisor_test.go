package managedruntime

import "testing"

func TestSupervisorDoesNotHandleNormalInvocation(t *testing.T) {
	for _, args := range [][]string{nil, {"host"}, {"host", "--normal-option"}} {
		code, handled := RunSupervisor(args)
		if handled || code != 0 {
			t.Fatalf("normal invocation was intercepted: code=%d handled=%v", code, handled)
		}
	}
}
