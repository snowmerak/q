package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/snowmerak/q/v2/pkg/app/config"
	"github.com/snowmerak/q/v2/pkg/llm/gateway"
)

type GatewayOptions struct {
	DataDir, WorkSession string
	Host                 string
	Port                 int
	NoAuth               *bool
	APIKeyEnv            string
}

func (o GatewayOptions) settings(g config.GatewayServerConfig) (config.GatewayServerConfig, error) {
	g.Enabled = true // Explicit start, independent of the embedded listener.
	if o.Host != "" {
		g.ListenIP = o.Host
	}
	if o.Port != 0 {
		g.Port = o.Port
	}
	if o.NoAuth != nil {
		g.NoAuth = *o.NoAuth
	}
	if o.APIKeyEnv != "" {
		if o.NoAuth != nil && *o.NoAuth {
			return g, errors.New("--no-auth and --api-key-env cannot be combined")
		}
		key := os.Getenv(o.APIKeyEnv)
		if key == "" || strings.ContainsAny(key, " \t\r\n") {
			return g, errors.New("--api-key-env requires a nonempty key without whitespace")
		}
		digest := sha256.Sum256([]byte(key))
		g.NoAuth = false
		g.APIKeyHashes = []string{hex.EncodeToString(digest[:])}
	}
	return g, g.Validate()
}

// RunGateway shares Q settings without opening the session database, acquiring
// its instance lock, or starting the administration and mobile servers.
func RunGateway(ctx context.Context, opts GatewayOptions) error {
	root, err := config.ResolveDataDir(opts.DataDir)
	if err != nil {
		return err
	}
	dir, err := config.WorkSessionDir(root, opts.WorkSession)
	if err != nil {
		return err
	}
	path := filepath.Join(dir, config.FileName)
	cfg, err := config.Load(path)
	if err != nil {
		return err
	}
	failed := make(chan error, 1)
	listener := &gatewayListener{failed: failed}
	var mg *managedGateway
	var active gateway.Config
	apply := func(next config.Config) error {
		settings, err := opts.settings(next.Server.Gateway)
		if err != nil {
			return err
		}
		providers := sessionGatewayConfig(next.GatewayConfig(), dir, opts.WorkSession)
		if mg == nil || !sameJSONConfig(active, providers) {
			built, err := gateway.NewPartialContext(ctx, providers)
			if err != nil {
				return fmt.Errorf("load providers: %w", err)
			}
			if err := built.ProviderInitError(); err != nil {
				slog.Warn("some gateway providers are unavailable", "error", err)
			}
			defer mg.Release()
			mg = newManagedGateway(built)
			active = providers
		}
		listener.configure(settings, mg, nil)
		return nil
	}
	if err := apply(cfg); err != nil {
		return err
	}
	defer func() {
		listener.close()
		mg.Release()
	}()
	listener.start(slog.Default())
	watcher, err := config.StartWatcher(ctx, path, cfg, func(_, next config.Config) {
		if err := apply(next); err != nil {
			select {
			case failed <- err:
			default:
			}
		}
	}, func(err error) { slog.Warn("gateway ignored invalid config", "error", err) })
	if err != nil {
		return err
	}
	defer watcher.Close()
	select {
	case <-ctx.Done():
		return nil
	case err := <-failed:
		return err
	}
}
