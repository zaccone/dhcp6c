package main

import (
	"context"
	"log"
	"os"
	"time"

	"dhcp6c-kea-bridge/internal/config"
	"dhcp6c-kea-bridge/internal/dhcp6c"
	"dhcp6c-kea-bridge/internal/kea"
	"dhcp6c-kea-bridge/internal/reconcile"
	"dhcp6c-kea-bridge/internal/state"
)

func main() {
	if err := run(); err != nil {
		log.Printf("level=error msg=%q", err.Error())
		os.Exit(1)
	}
}

func run() error {
	cfgPath := os.Getenv("DHCP6C_KEA_BRIDGE_CONFIG")
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return err
	}

	ev, err := dhcp6c.ParseEventFromEnv(os.Getenv)
	if err != nil {
		return err
	}

	st, err := state.New(cfg.StateFile)
	if err != nil {
		return err
	}

	client := kea.NewClient(cfg.Kea.URL, cfg.Kea.Service, time.Duration(cfg.Kea.TimeoutSeconds)*time.Second)
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(cfg.Kea.TimeoutSeconds)*time.Second)
	defer cancel()

	changed, err := reconcile.Reconcile(ctx, ev, cfg, st, client)
	if err != nil {
		return err
	}
	log.Printf("level=info msg=%q ifname=%s reason=%s changed=%t", "reconcile completed", ev.IFName, ev.Reason, changed)
	return nil
}
