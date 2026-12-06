package api

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"detur.dev/server/internal/store"
)

const (
	maxPresets        = 10
	maxProfileNameLen = 40
)

func checkPresetName(kind string, seen map[string]bool, raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", fmt.Errorf("%s: name is required", kind)
	}
	if utf8.RuneCountInString(name) > maxProfileNameLen {
		return "", fmt.Errorf("%s %q: name longer than %d characters", kind, name, maxProfileNameLen)
	}
	key := strings.ToLower(name)
	if seen[key] {
		return "", fmt.Errorf("%s %q: duplicate name", kind, name)
	}
	seen[key] = true
	return name, nil
}

func cleanProfiles(in []store.RedirectProfile) ([]store.RedirectProfile, error) {
	if len(in) > maxPresets {
		return nil, fmt.Errorf("at most %d redirect profiles", maxPresets)
	}
	out := make([]store.RedirectProfile, 0, len(in))
	seen := map[string]bool{}
	for _, p := range in {
		name, err := checkPresetName("redirect profile", seen, p.Name)
		if err != nil {
			return nil, err
		}
		prof := store.RedirectProfile{Name: name, IOS: strings.TrimSpace(p.IOS), Android: strings.TrimSpace(p.Android), Web: strings.TrimSpace(p.Web)}
		for _, f := range []struct{ field, v string }{
			{"ios", prof.IOS}, {"android", prof.Android}, {"web", prof.Web},
		} {
			if err := validTarget("redirect profile "+f.field, f.v); err != nil {
				return nil, fmt.Errorf("redirect profile %q: %w", name, err)
			}
		}
		out = append(out, prof)
	}
	return out, nil
}

func cleanSocialPresets(in []store.SocialPreset) ([]store.SocialPreset, error) {
	if len(in) > maxPresets {
		return nil, fmt.Errorf("at most %d social presets", maxPresets)
	}
	out := make([]store.SocialPreset, 0, len(in))
	seen := map[string]bool{}
	for _, p := range in {
		name, err := checkPresetName("social preset", seen, p.Name)
		if err != nil {
			return nil, err
		}
		preset := store.SocialPreset{
			Name:        name,
			Title:       strings.TrimSpace(p.Title),
			Description: strings.TrimSpace(p.Description),
			Image:       strings.TrimSpace(p.Image),
		}
		if err := validOGFields(preset.Title, preset.Description, preset.Image, "title", "description", "image"); err != nil {
			return nil, fmt.Errorf("social preset %q: %w", name, err)
		}
		out = append(out, preset)
	}
	return out, nil
}
