// Package textfont loads fonts for server-side image rendering (tweet and
// rank cards). It primarily uses the Go font family embedded via
// golang.org/x/image/font/gofont, so rendering works identically on every
// host and container image.
//
// This replaces the previous approach of probing distro-specific system
// font paths (/usr/share/fonts/truetype/dejavu/... on Debian vs
// /usr/share/fonts/dejavu/... on Alpine). When the tweet renderer's
// candidate list missed the Alpine path, it found no font at all and
// silently produced a textless (blank) image on the deployed server.
//
// Set SPECTER_FONT to a .ttf path to override the embedded font.
package textfont

import (
	"fmt"
	"os"
	"sync"

	"github.com/fogleman/gg"
	"github.com/golang/freetype/truetype"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
)

var (
	regularOnce sync.Once
	regularFont *truetype.Font
	regularErr  error

	boldOnce sync.Once
	boldFont *truetype.Font
	boldErr  error
)

// Face returns a font face at the given point size. The bold variant is used
// when bold is true (unless SPECTER_FONT overrides both weights).
func Face(bold bool, points float64) (font.Face, error) {
	if override := os.Getenv("SPECTER_FONT"); override != "" {
		data, err := os.ReadFile(override)
		if err != nil {
			return nil, fmt.Errorf("read SPECTER_FONT %q: %w", override, err)
		}
		f, err := truetype.Parse(data)
		if err != nil {
			return nil, fmt.Errorf("parse SPECTER_FONT %q: %w", override, err)
		}
		return truetype.NewFace(f, &truetype.Options{Size: points}), nil
	}

	f, err := embeddedFont(bold)
	if err != nil {
		return nil, err
	}
	return truetype.NewFace(f, &truetype.Options{Size: points}), nil
}

// Load sets the given face on a gg context.
func Load(dc *gg.Context, bold bool, points float64) error {
	face, err := Face(bold, points)
	if err != nil {
		return err
	}
	dc.SetFontFace(face)
	return nil
}

func embeddedFont(bold bool) (*truetype.Font, error) {
	if bold {
		boldOnce.Do(func() {
			boldFont, boldErr = truetype.Parse(gobold.TTF)
		})
		return boldFont, boldErr
	}
	regularOnce.Do(func() {
		regularFont, regularErr = truetype.Parse(goregular.TTF)
	})
	return regularFont, regularErr
}
