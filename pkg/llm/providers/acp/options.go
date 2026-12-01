package acp

import (
	"io"
	"slices"
	"time"
)

type config struct {
	command          string
	args             []string
	environment      []string
	cwd              string
	model            string
	mode             string
	permissionPolicy string
	initTimeout      time.Duration
	stderr           io.Writer
	clientInfo       implementation
	transportFactory func() (transport, error)
}

type Option func(*Provider)

func WithCommand(command string, args ...string) Option {
	return func(p *Provider) {
		p.config.command = command
		p.config.args = slices.Clone(args)
	}
}

func WithEnvironment(values ...string) Option {
	return func(p *Provider) { p.config.environment = append(p.config.environment, values...) }
}

func WithWorkingDirectory(cwd string) Option {
	return func(p *Provider) { p.config.cwd = cwd }
}

func WithModel(model string) Option {
	return func(p *Provider) { p.config.model = model }
}

func WithMode(mode string) Option {
	return func(p *Provider) { p.config.mode = mode }
}

func WithPermissionPolicy(policy string) Option {
	return func(p *Provider) { p.config.permissionPolicy = policy }
}

func WithInitTimeout(timeout time.Duration) Option {
	return func(p *Provider) {
		if timeout > 0 {
			p.config.initTimeout = timeout
		}
	}
}

func WithStderr(w io.Writer) Option {
	return func(p *Provider) { p.config.stderr = w }
}

func WithClientInfo(name, version string) Option {
	return func(p *Provider) { p.config.clientInfo = implementation{Name: name, Version: version} }
}

func withTransportFactory(factory func() (transport, error)) Option {
	return func(p *Provider) { p.config.transportFactory = factory }
}
