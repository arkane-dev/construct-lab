package main

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/arkane-dev/neondeck/llm"
	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// Model calls run in Go. The frontend starts a call with an id it picks, then listens:
//
//	"llm:<id>"      each piece of text as it arrives
//	"llm:<id>:end"  a ChatEnd: the result, or an error
//
// ChatCancel(id) stops a call at any point. Keys never reach the webview.

type ChatEnd struct {
	Result llm.Result `json:"result"`
	Error  string     `json:"error"`
}

type chats struct {
	mu      sync.Mutex
	running map[string]context.CancelFunc
}

func (a *App) provider(ctx context.Context, id string) (llm.Provider, error) {
	s := a.settings.Load()
	for _, c := range s.Providers {
		if c.ID == id {
			return llm.New(ctx, c)
		}
	}
	return nil, fmt.Errorf("no provider %q in the settings", id)
}

// ProviderModels lists the models a saved provider offers. Also the "test connection" check.
func (a *App) ProviderModels(providerID string) ([]llm.Model, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	p, err := a.provider(ctx, providerID)
	if err != nil {
		return nil, err
	}
	ms, err := p.Models(ctx)
	if ms == nil {
		ms = []llm.Model{}
	}
	return ms, err
}

// ChatStart begins a streaming call. An empty provider or model uses the defaults.
func (a *App) ChatStart(id, providerID string, req llm.Request) error {
	s := a.settings.Load()
	if providerID == "" {
		providerID = s.DefaultProvider
	}
	if req.Model == "" {
		req.Model = s.DefaultModel
	}
	if req.Model == "" {
		return errors.New("no model is chosen yet: pick a default model in Settings")
	}
	ctx, cancel := context.WithCancel(context.Background())
	p, err := a.provider(ctx, providerID)
	if err != nil {
		cancel()
		return err
	}
	a.chats.mu.Lock()
	if a.chats.running == nil {
		a.chats.running = map[string]context.CancelFunc{}
	}
	a.chats.running[id] = cancel
	a.chats.mu.Unlock()

	go func() {
		defer a.ChatCancel(id)
		res, err := p.Stream(ctx, req, func(t string) { wruntime.EventsEmit(a.ctx, "llm:"+id, t) })
		end := ChatEnd{Result: res}
		switch {
		case errors.Is(err, context.Canceled):
			end.Error = "stopped"
		case err != nil:
			end.Error = err.Error()
		}
		wruntime.EventsEmit(a.ctx, "llm:"+id+":end", end)
	}()
	return nil
}

// ChatCancel stops a running call. Calling it for a finished call does nothing.
func (a *App) ChatCancel(id string) {
	a.chats.mu.Lock()
	defer a.chats.mu.Unlock()
	if cancel, ok := a.chats.running[id]; ok {
		cancel()
		delete(a.chats.running, id)
	}
}
