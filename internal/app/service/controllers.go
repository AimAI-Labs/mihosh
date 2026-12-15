package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/AimAI-Labs/mihosh/internal/infrastructure/api"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/fsutil"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
)

type SavedController struct {
	Name    string `json:"name"`
	Address string `json:"address"`
	Secret  string `json:"secret,omitempty"`
	Access  string `json:"access,omitempty"`
}

// AccessMode returns the normalized controller access level, defaulting to read-only.
func (c SavedController) AccessMode() api.ControllerAccess {
	switch strings.ToLower(strings.TrimSpace(c.Access)) {
	case string(api.ControllerAccessRuntimeControl):
		return api.ControllerAccessRuntimeControl
	default:
		return api.ControllerAccessReadOnly
	}
}

// AllowsRuntimeControl reports whether the saved controller allows safe runtime mutations.
func (c SavedController) AllowsRuntimeControl() bool {
	return c.AccessMode() == api.ControllerAccessRuntimeControl
}

func normalizeControllerAccess(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", string(api.ControllerAccessReadOnly):
		return "", nil
	case string(api.ControllerAccessRuntimeControl):
		return string(api.ControllerAccessRuntimeControl), nil
	default:
		return "", errors.New(i18n.T("controllers.invalid_access"))
	}
}

// ResolveSavedController looks up a saved controller by alias (case-insensitive).
func ResolveSavedController(name string) (SavedController, error) {
	target := strings.TrimSpace(name)
	if target == "" {
		return SavedController{}, errors.New(i18n.T("controllers.invalid_name"))
	}
	entries, err := ListSavedControllers()
	if err != nil {
		return SavedController{}, err
	}
	for _, entry := range entries {
		if strings.EqualFold(entry.Name, target) {
			return entry, nil
		}
	}
	return SavedController{}, errors.New(i18n.Tf("controllers.not_found", target))
}

var ErrControllerAuth = errors.New("Mihomo controller rejected authentication")

func ListSavedControllers() ([]SavedController, error) {
	root, err := config.GetConfigDir()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(filepath.Join(root, "controllers.json"))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var entries []SavedController
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil, errors.New(i18n.T("controllers.invalid_file"))
	}
	return entries, nil
}

func SaveController(entry SavedController) ([]SavedController, error) {
	return saveControllerEntry("", entry, true)
}

func SaveControllerEntry(previousName string, entry SavedController) ([]SavedController, error) {
	return saveControllerEntry(strings.TrimSpace(previousName), entry, false)
}

func saveControllerEntry(previousName string, entry SavedController, upsert bool) ([]SavedController, error) {
	entry.Name = strings.TrimSpace(entry.Name)
	entry.Address = strings.TrimSpace(entry.Address)
	entry.Secret = strings.TrimSpace(entry.Secret)
	access, accessErr := normalizeControllerAccess(entry.Access)
	if accessErr != nil {
		return nil, accessErr
	}
	entry.Access = access
	if entry.Name == "" || strings.ContainsFunc(entry.Name, unicode.IsControl) {
		return nil, errors.New(i18n.T("controllers.invalid_name"))
	}
	address, err := parseControllerAddress(entry.Address)
	if err != nil {
		return nil, err
	}
	entry.Address = address
	var entries []SavedController
	err = config.WithLockedConfig(func(*config.Config) error {
		var err error
		entries, err = ListSavedControllers()
		if err != nil {
			return err
		}
		if upsert {
			i := slices.IndexFunc(entries, func(other SavedController) bool { return strings.EqualFold(entry.Name, other.Name) })
			if i >= 0 {
				entries[i] = entry
			} else {
				entries = append(entries, entry)
			}
		} else if previousName == "" {
			if slices.ContainsFunc(entries, func(other SavedController) bool { return strings.EqualFold(entry.Name, other.Name) }) {
				return errors.New(i18n.T("controllers.duplicate_name"))
			}
			entries = append(entries, entry)
		} else {
			if !strings.EqualFold(previousName, entry.Name) &&
				slices.ContainsFunc(entries, func(other SavedController) bool { return strings.EqualFold(entry.Name, other.Name) }) {
				return errors.New(i18n.T("controllers.duplicate_name"))
			}
			i := slices.IndexFunc(entries, func(other SavedController) bool { return strings.EqualFold(previousName, other.Name) })
			if i >= 0 {
				entries[i] = entry
			} else {
				entries = append(entries, entry)
			}
		}
		return writeSavedControllers(entries)
	})
	return entries, err
}

func DeleteController(name string) ([]SavedController, error) {
	target := strings.TrimSpace(name)
	var entries []SavedController
	err := config.WithLockedConfig(func(*config.Config) error {
		var err error
		entries, err = ListSavedControllers()
		if err != nil {
			return err
		}
		entries = slices.DeleteFunc(entries, func(entry SavedController) bool {
			return strings.EqualFold(entry.Name, target)
		})
		return writeSavedControllers(entries)
	})
	return entries, err
}

func writeSavedControllers(entries []SavedController) error {
	slices.SortFunc(entries, func(a, b SavedController) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	root, err := config.GetConfigDir()
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(filepath.Join(root, "controllers.json"), data, fsutil.WriteOptions{Perm: 0600, DirPerm: 0700, EnsureDir: true})
}

func parseControllerAddress(address string) (string, error) {
	if !strings.Contains(address, "://") {
		address = "http://" + address
	}
	u, err := url.Parse(address)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Fragment != "" || u.ForceQuery || u.RawQuery != "" ||
		(u.Scheme != "http" && u.Scheme != "https") {
		return "", errors.New(i18n.T("controllers.invalid_address"))
	}
	return api.ControllerHTTPURL(address), nil
}

func CheckController(ctx context.Context, endpoint MihomoEndpoint) (string, error) {
	client := api.NewClient(endpoint, 3000)
	if _, err := client.GetConfigsContext(ctx); err != nil {
		return "", controllerCheckError(err)
	}
	version, err := client.GetVersionContext(ctx)
	if err != nil {
		return "", controllerCheckError(err)
	}
	return version.Version, nil
}

func controllerCheckError(err error) error {
	var status *api.APIError
	if errors.As(err, &status) && (status.StatusCode == http.StatusUnauthorized || status.StatusCode == http.StatusForbidden) {
		return ErrControllerAuth
	}
	return errors.New(i18n.T("controllers.unreachable"))
}
