package app

import (
	"context"
	"errors"
	"testing"
)

type waitingRunner struct{}

func (waitingRunner) Run(ctx context.Context) error {
	<-ctx.Done()
	return ctx.Err()
}

type runnerFunc func(context.Context) error

func (f runnerFunc) Run(ctx context.Context) error {
	return f(ctx)
}

func TestApplicationRunsBothClients(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	started := make(chan struct{}, 2)
	stopped := make(chan struct{}, 2)
	client := runnerFunc(func(ctx context.Context) error {
		started <- struct{}{}
		<-ctx.Done()
		stopped <- struct{}{}
		return ctx.Err()
	})
	application := Application{telegram: client, account: client}
	done := make(chan error, 1)
	go func() { done <- application.Run(ctx) }()
	<-started
	<-started
	cancel()
	if err := <-done; err != nil || len(stopped) != 2 {
		t.Fatal("both clients must stop on cancellation", err)
	}
}

func TestApplicationClientFailure(t *testing.T) {
	for _, accountFails := range []bool{false, true} {
		want := errors.New("connection failed")
		failing := runnerFunc(func(context.Context) error { return want })
		application := Application{telegram: failing, account: waitingRunner{}}
		if accountFails {
			application.telegram, application.account = application.account, application.telegram
		}
		if err := application.Run(t.Context()); !errors.Is(err, want) {
			t.Fatal("client failure was lost", err)
		}
	}
}

func TestApplicationUnexpectedStop(t *testing.T) {
	application := Application{telegram: runnerFunc(func(context.Context) error { return nil }), account: waitingRunner{}}
	if err := application.Run(t.Context()); err == nil {
		t.Fatal("unexpected client stop was ignored")
	}
}
