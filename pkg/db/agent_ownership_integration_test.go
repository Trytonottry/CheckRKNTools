package db

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"ip_checker/pkg/models"
)

func TestTelegramAgentOwnershipLifecycle(t *testing.T) {
	url := os.Getenv("TEST_DB_URL")
	if url == "" {
		t.Skip("TEST_DB_URL is not set")
	}
	store, err := NewTSDBStore(url)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	ctx := context.Background()
	ownerID := time.Now().UnixNano()
	prefix := fmt.Sprintf("tg-%d", ownerID)

	first, err := store.CreateEnrollmentTokenForOwner(ctx, prefix+"-one", ownerID, 5*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateEnrollmentTokenForOwner(ctx, prefix+"-two", ownerID, 5*time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateEnrollmentTokenForOwner(ctx, prefix+"-three", ownerID, 5*time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateEnrollmentTokenForOwner(ctx, prefix+"-four", ownerID, 5*time.Minute); !errors.Is(err, ErrAgentLimitReached) {
		t.Fatalf("fourth pending enrollment error = %v, want ErrAgentLimitReached", err)
	}

	agentToken, err := newSecret("agt")
	if err != nil {
		t.Fatal(err)
	}
	requestID, err := newUUID()
	if err != nil {
		t.Fatal(err)
	}
	credential, err := store.RedeemEnrollmentToken(ctx, first.Token, requestID, agentToken, models.AgentMetadata{
		Host: prefix, OS: "linux", Arch: "amd64", Version: "test",
	})
	if err != nil {
		t.Fatal(err)
	}
	owned, err := store.ListOwnedAgents(ctx, ownerID)
	if err != nil {
		t.Fatal(err)
	}
	if len(owned) != 1 || owned[0].ID != credential.AgentID {
		t.Fatalf("owned agents = %+v, want only enrolled agent %s", owned, credential.AgentID)
	}
	otherOwner, err := store.ListOwnedAgents(ctx, ownerID+1)
	if err != nil {
		t.Fatal(err)
	}
	if len(otherOwner) != 0 {
		t.Fatalf("another owner sees agents: %+v", otherOwner)
	}
	if err := store.RevokeOwnedAgent(ctx, ownerID+1, credential.AgentID); !errors.Is(err, ErrAgentNotFound) {
		t.Fatalf("cross-owner revoke error = %v, want ErrAgentNotFound", err)
	}
	if err := store.RevokeOwnedAgent(ctx, ownerID, credential.AgentID); err != nil {
		t.Fatal(err)
	}
	if err := store.RevokeOwnedAgent(ctx, ownerID, credential.AgentID); !errors.Is(err, ErrAgentNotFound) {
		t.Fatalf("second revoke error = %v, want ErrAgentNotFound", err)
	}
}
