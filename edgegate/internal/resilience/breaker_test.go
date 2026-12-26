package resilience

import (
	"testing"
	"time"
)

func TestBreakerClosedOpenHalfOpenClosed(t *testing.T) {
	b := NewBreaker(2, 10*time.Second)
	clock := time.Unix(0, 0)
	b.now = func() time.Time { return clock }

	b.OnFailure()
	if b.State() != Closed {
		t.Fatal("deveria continuar Closed com 1 falha")
	}
	b.OnFailure()
	if b.State() != Open || b.Allow() {
		t.Fatal("deveria abrir após o limiar e rejeitar")
	}
	clock = clock.Add(11 * time.Second)
	if !b.Allow() || b.State() != HalfOpen {
		t.Fatal("após o cooldown deveria liberar uma sonda em HalfOpen")
	}
	if b.Allow() {
		t.Fatal("só uma sonda deve passar por vez")
	}
	b.OnSuccess()
	if b.State() != Closed {
		t.Fatal("sucesso da sonda deveria fechar o circuito")
	}
}

func TestHalfOpenFailureReopens(t *testing.T) {
	b := NewBreaker(1, time.Second)
	clock := time.Unix(0, 0)
	b.now = func() time.Time { return clock }
	b.OnFailure()
	clock = clock.Add(2 * time.Second)
	b.Allow()
	b.OnFailure()
	if b.State() != Open {
		t.Fatal("falha na sonda deveria reabrir o circuito")
	}
}
