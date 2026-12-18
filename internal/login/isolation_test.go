package login_test

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/Harville-Labs/hatch/internal/login"
)

func TestAProbeWaitsUntilThePolicyBlocksTheClusterAPI(t *testing.T) {
	tries := 0
	dial := func(context.Context) error {
		tries++
		if tries < 3 {
			return nil
		}
		return errors.New("connection refused")
	}
	if !login.AwaitIsolation(context.Background(), dial, time.Millisecond) || tries != 3 {
		t.Fatalf("held after %d tries, want true after 3", tries)
	}
}

func TestAProbeGivesUpWaitingWhenNoPolicyEverHoldsIt(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if login.AwaitIsolation(ctx, func(context.Context) error { return nil }, time.Millisecond) {
		t.Fatal("a cluster API that always answers counted as isolation")
	}
}

func TestADialThatFailsOnlyBecauseTheWaitEndedIsntIsolation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	dial := func(ctx context.Context) error {
		cancel()
		return ctx.Err()
	}
	if login.AwaitIsolation(ctx, dial, time.Millisecond) {
		t.Fatal("the end of the wait counted as isolation")
	}
}

func TestDialTCPSaysWhetherTheAddressAnswers(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	if err := login.DialTCP(addr, time.Second)(context.Background()); err != nil {
		t.Fatalf("a listening address: %v", err)
	}
	_ = l.Close()
	if login.DialTCP(addr, time.Second)(context.Background()) == nil {
		t.Fatal("a closed address answered")
	}
}
