package auth

import "testing"

func TestEnsureMicroReconcilesLegacyAgentAccount(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	SetAccountForTest(&Account{ID: MicroID, Name: MicroName, Agent: true})
	t.Cleanup(func() { RemoveAccountForTest(MicroID) })

	EnsureMicro()

	got, err := GetAccount(MicroID)
	if err != nil {
		t.Fatalf("GetAccount(%q): %v", MicroID, err)
	}
	if !got.Agent || !got.Approved {
		t.Fatalf("legacy Micro account = %#v, want agent and approved", got)
	}
}

func TestEnsureMicroDoesNotApproveHumanAccountCollision(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	SetAccountForTest(&Account{ID: MicroID, Name: "A person"})
	t.Cleanup(func() { RemoveAccountForTest(MicroID) })

	EnsureMicro()

	got, err := GetAccount(MicroID)
	if err != nil {
		t.Fatalf("GetAccount(%q): %v", MicroID, err)
	}
	if got.Agent || got.Approved {
		t.Fatalf("human account collision = %#v, want unchanged", got)
	}
}
