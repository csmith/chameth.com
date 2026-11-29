package char

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"chameth.com/chameth.com/features/shortcodes"
	"chameth.com/chameth.com/features/wow"
	"tailscale.com/tsnet"
)

const (
	shortcodeVersion        = 1
	foreverShortcodeVersion = 1
	refreshFrequency        = 4 * time.Hour
)

func RegisterShortcodes(mgr *shortcodes.Manager, ts *tsnet.Server) {
	mgr.RegisterData(
		"wowchar",
		shortcodeVersion,
		func(ctx context.Context, args []string) (shortcodes.Result[Data], error) {
			return retrieve(ctx, ts.HTTPClient(), args)
		},
		render,
	)
	mgr.RegisterData(
		"foreverchar",
		foreverShortcodeVersion,
		func(ctx context.Context, args []string) (shortcodes.Result[Data], error) {
			return retrieveForever(ctx, ts.HTTPClient(), args)
		},
		renderForever,
	)
}

// Both shortcodes take two identifying arguments and an optional date.
func parseArgs(shortcode, usage string, args []string) (first, second string, at time.Time, err error) {
	if len(args) < 2 || len(args) > 3 {
		return "", "", time.Time{}, fmt.Errorf("%s requires 2 or 3 arguments (%s [date])", shortcode, usage)
	}

	first, second = args[0], args[1]
	if len(args) == 3 {
		at, err = time.Parse("2006-01-02", args[2])
		if err != nil {
			return "", "", time.Time{}, fmt.Errorf("invalid date: %s (expected YYYY-MM-DD)", args[2])
		}
	}

	return first, second, at, nil
}

func retrieve(ctx context.Context, client *http.Client, args []string) (shortcodes.Result[Data], error) {
	realm, name, at, err := parseArgs("wowchar", "realm character", args)
	if err != nil {
		return shortcodes.Result[Data]{}, err
	}

	c, err := wow.GetCharacter(ctx, client, realm, name, atParam(at))
	if err != nil {
		return shortcodes.Result[Data]{}, fmt.Errorf("failed to fetch character: %w", err)
	}
	if c.Profile == nil {
		return shortcodes.Result[Data]{}, fmt.Errorf("character %s-%s has no profile data", name, realm)
	}

	imagePath, err := ensurePortrait(ctx, client, c, at, livePortraitPath(c.Profile.Name), c.Profile.Name)
	if err != nil {
		return shortcodes.Result[Data]{}, fmt.Errorf("failed to rehost portrait: %w", err)
	}

	return shortcodes.Result[Data]{
		Data:      buildData(c, imagePath),
		RefreshAt: shortcodes.RefreshUntil(refreshFrequency, at),
	}, nil
}

func retrieveForever(ctx context.Context, client *http.Client, args []string) (shortcodes.Result[Data], error) {
	first, surname, at, err := parseArgs("foreverchar", "firstname surname", args)
	if err != nil {
		return shortcodes.Result[Data]{}, err
	}
	key := foreverKey(first, surname)

	c, err := wow.GetForeverCharacter(ctx, client, key, atParam(at))
	if err != nil {
		return shortcodes.Result[Data]{}, fmt.Errorf("failed to fetch character: %w", err)
	}
	if c.Profile == nil {
		return shortcodes.Result[Data]{}, fmt.Errorf("character %s has no profile data", key)
	}

	fullName := strings.TrimSpace(c.Profile.Name + " " + c.Profile.Surname)
	imagePath, err := ensurePortrait(ctx, client, c, at, foreverPortraitPath(key), fullName)
	if err != nil {
		return shortcodes.Result[Data]{}, fmt.Errorf("failed to rehost portrait: %w", err)
	}

	data := buildData(c, imagePath)
	data.Name = fullName
	return shortcodes.Result[Data]{
		Data:      data,
		RefreshAt: shortcodes.RefreshUntil(refreshFrequency, at),
	}, nil
}

func render(_ []string, data Data, _ *shortcodes.Context) (string, error) {
	data.Links = []Link{
		{
			Label: "View on blizzard.com",
			URL:   "https://worldofwarcraft.blizzard.com/en-gb/character/eu/" + data.RealmLower + "/" + data.NameLower,
		},
		{
			Label: "View on raider.io",
			URL:   "https://raider.io/characters/eu/" + data.RealmLower + "/" + data.Name,
		},
	}
	return renderTemplate(data)
}

func renderForever(args []string, data Data, _ *shortcodes.Context) (string, error) {
	first, surname, _, err := parseArgs("foreverchar", "firstname surname", args)
	if err != nil {
		return "", err
	}
	data.Links = []Link{
		{
			Label: "View on blizzard.com",
			URL: "https://worldofwarcraft.blizzard.com/en-gb/forever/eu/armory/character/" +
				foreverKey(first, surname),
		},
	}
	return renderTemplate(data)
}

func foreverKey(first, surname string) string {
	return strings.ToLower(first + "-" + surname)
}

func atParam(at time.Time) string {
	if at.IsZero() {
		return ""
	}
	return at.Format("2006-01-02")
}
