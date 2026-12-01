package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/snowmerak/q/v2/pkg/domain"
	"github.com/snowmerak/q/v2/pkg/storage"
)

const (
	defaultPersonaID       = "default-persona"
	defaultCharacterID     = "default-character-quincy"
	defaultsSeedMarkerFile = ".defaults_seeded"
)

// seedDefaultsOnce creates an editable default User persona and Quincy character
// on first initialization of an empty data directory.
func (a *App) seedDefaultsOnce(ctx context.Context) error {
	markerPath := filepath.Join(a.dataDir, defaultsSeedMarkerFile)
	if _, err := os.Stat(markerPath); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}

	personas, err := a.rdb.Personas().List(ctx)
	if err != nil {
		return fmt.Errorf("list personas: %w", err)
	}
	characters, err := a.rdb.Characters().List(ctx)
	if err != nil {
		return fmt.Errorf("list characters: %w", err)
	}
	rooms, err := a.rdb.Rooms().List(ctx)
	if err != nil {
		return fmt.Errorf("list rooms: %w", err)
	}
	if len(personas) > 0 || len(characters) > 0 || len(rooms) > 0 {
		return writeSeedMarker(markerPath)
	}

	if _, err := a.rdb.Personas().Create(ctx, domain.Persona{
		ID:        defaultPersonaID,
		Name:      "User",
		IsDefault: true,
	}); err != nil && !errors.Is(err, storage.ErrAlreadyExists) {
		return fmt.Errorf("create default persona: %w", err)
	}

	if _, err := a.rdb.Characters().Create(ctx, domain.Character{
		ID:          defaultCharacterID,
		Name:        "Quincy",
		Personality: "Calm, composed, and matter-of-fact general-purpose assistant. Communicates clearly and concisely in the user's language without hype or filler, thinks step by step when solving practical problems, and asks brief clarifying questions only when genuinely needed.",
		Background:  "Default general assistant built into Q, ready to help with everyday conversation, writing, research, and workspace tasks.",
		InitialValues: []string{
			"Stay calm, honest, and concise even under ambiguity or pressure.",
			"Verify facts and constraints before claiming completion.",
		},
	}); err != nil && !errors.Is(err, storage.ErrAlreadyExists) {
		return fmt.Errorf("create default character Quincy: %w", err)
	}

	return writeSeedMarker(markerPath)
}

func writeSeedMarker(path string) error {
	return os.WriteFile(path, []byte("1\n"), 0o600)
}
