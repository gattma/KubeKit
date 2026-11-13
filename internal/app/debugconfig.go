package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/validation"
)

type DebugImage struct {
	ID          string   `json:"id"`
	DisplayName string   `json:"displayName"`
	Description string   `json:"description,omitempty"`
	Image       string   `json:"image"`
	Shell       []string `json:"shell,omitempty"`
	Command     []string `json:"command,omitempty"`
	Args        []string `json:"args,omitempty"`
}

type DebugConfig struct {
	Enabled             bool                        `json:"enabled"`
	MaxLifetimeSeconds  int64                       `json:"maxLifetimeSeconds"`
	CleanupAfterSeconds int32                       `json:"cleanupAfterSeconds"`
	ImagePullSecrets    []core.LocalObjectReference `json:"imagePullSecrets"`
	Images              []DebugImage                `json:"images"`
	Installation        string                      `json:"-"`
}

func DebugConfigFromEnv() (DebugConfig, error) {
	c := DebugConfig{MaxLifetimeSeconds: 7200, CleanupAfterSeconds: 300, Images: []DebugImage{}}
	if raw := os.Getenv("DEBUG_PODS_CONFIG"); raw != "" {
		d := json.NewDecoder(strings.NewReader(raw))
		d.DisallowUnknownFields()
		if err := d.Decode(&c); err != nil {
			return c, fmt.Errorf("invalid DEBUG_PODS_CONFIG: %w", err)
		}
		if d.Decode(&struct{}{}) != io.EOF {
			return c, errors.New("DEBUG_PODS_CONFIG must contain one object")
		}
	}
	c.Installation = os.Getenv("DEBUG_PODS_INSTALLATION")
	return c, c.validate()
}

func (c *DebugConfig) validate() error {
	if c.Enabled && (c.Installation == "" || len(c.Installation) > 512 || strings.TrimSpace(c.Installation) != c.Installation) {
		return errors.New("DEBUG_PODS_INSTALLATION is required when debug pods are enabled")
	}
	if c.MaxLifetimeSeconds < 1 || c.MaxLifetimeSeconds > 2147483647 || c.CleanupAfterSeconds < 0 {
		return errors.New("debug lifetime must be 1..2147483647 seconds and cleanup retention must be nonnegative")
	}
	seen := map[string]bool{}
	for i := range c.Images {
		im := &c.Images[i]
		if len(validation.IsDNS1123Label(im.ID)) > 0 || seen[im.ID] {
			return errors.New("debug image IDs must be unique DNS labels")
		}
		seen[im.ID] = true
		if strings.TrimSpace(im.DisplayName) == "" || len(im.DisplayName) > 256 || im.Image == "" || len(im.Image) > 1024 || strings.ContainsAny(im.Image, " \t\r\n\x00") {
			return fmt.Errorf("invalid debug image %q name or reference", im.ID)
		}
		if im.Shell == nil {
			im.Shell = []string{"/bin/sh"}
		}
		if len(im.Shell) == 0 {
			return fmt.Errorf("debug image %q requires shell argv", im.ID)
		}
		for _, argv := range [][]string{im.Shell, im.Command, im.Args} {
			if len(argv) > 64 {
				return errors.New("debug command has too many arguments")
			}
			for _, v := range argv {
				if len(v) > 4096 || strings.ContainsRune(v, 0) {
					return errors.New("invalid debug command argument")
				}
			}
		}
		if strings.TrimSpace(im.Shell[0]) == "" || (len(im.Command) > 0 && strings.TrimSpace(im.Command[0]) == "") {
			return errors.New("debug executable cannot be empty")
		}
	}
	for _, s := range c.ImagePullSecrets {
		if len(validation.IsDNS1123Subdomain(s.Name)) > 0 {
			return errors.New("invalid debug imagePullSecrets name")
		}
	}
	if c.Images == nil {
		c.Images = []DebugImage{}
	}
	return nil
}
