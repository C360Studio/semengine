package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"

	"github.com/c360studio/semengine/internal/keycase"
	"github.com/c360studio/semengine/internal/tlsutil"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/security"
)

// natsAuth is the part of a document's nats section that only the loads that
// return client options accept. It holds paths, never a secret.
type natsAuth struct {
	CredentialsFile *string                   `json:"credentials_file"`
	NKeySeedFile    *string                   `json:"nkey_seed_file"`
	TokenFile       *string                   `json:"token_file"`
	TLS             *security.ClientTLSConfig `json:"tls"`
}

// LoadFileWithNATSOptions loads configuration from a file as LoadFile does, and
// also accepts nats.credentials_file, nats.nkey_seed_file, nats.token_file and
// nats.tls. The returned options apply those settings: pass them to
// natsclient.NewClient beside your own. There is none when the document sets
// none. The Config does not hold the settings, so a program that drops the
// options connects without them.
//
// The load opens none of the files the settings name. NewClient does, and its
// error about one names the key and the path.
func (l *Loader) LoadFileWithNATSOptions(path string) (*Config, []natsclient.ClientOption, error) {
	data, err := safeReadFile(path)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to load %s: %w", path, err)
	}
	cfg, options, err := l.loadWithNATSOptions(data)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to load %s: %w", path, err)
	}
	return cfg, options, nil
}

// LoadFromBytesWithNATSOptions is LoadFileWithNATSOptions for a document already
// in memory.
func (l *Loader) LoadFromBytesWithNATSOptions(data []byte) (*Config, []natsclient.ClientOption, error) {
	cfg, options, err := l.loadWithNATSOptions(data)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to parse config: %w", err)
	}
	return cfg, options, nil
}

func (l *Loader) loadWithNATSOptions(data []byte) (*Config, []natsclient.ClientOption, error) {
	raw, err := parseDocument(data)
	if err != nil {
		return nil, nil, err
	}
	authType := reflect.TypeFor[natsAuth]()
	names := slices.Sorted(maps.Keys(keycase.Fields(authType)))
	settings := takeKeys(objectsFolded([]map[string]any{raw}, "nats"), names)
	if err := rejectKeys(raw, names...); err != nil {
		return nil, nil, err
	}
	options, err := natsOptions(settings, authType)
	if err != nil {
		return nil, nil, err
	}
	cfg, err := l.mergeFromMap(l.getDefaults(), raw)
	if err != nil {
		return nil, nil, err
	}
	cfg, err = l.applyEnvAndReserve(cfg)
	if err != nil {
		return nil, nil, err
	}
	return cfg, options, nil
}

// takeKeys removes from objects every key equal to one of names in any letter
// case, and returns what it removed, as written.
func takeKeys(objects []map[string]any, names []string) map[string]any {
	taken := make(map[string]any)
	for _, object := range objects {
		for key, value := range object {
			if slices.ContainsFunc(names, func(name string) bool { return strings.EqualFold(name, key) }) {
				taken[key] = value
				delete(object, key)
			}
		}
	}
	return taken
}

// natsOptions checks the settings taken from a nats section and returns the
// client options that apply them. It opens no file.
func natsOptions(settings map[string]any, authType reflect.Type) ([]natsclient.ClientOption, error) {
	if err := keycase.Check(settings, authType, "nats"); err != nil {
		return nil, err
	}
	keys, levels := undeclaredKeys(settings, authType, "nats", append([]reflect.Type{authType}, closedTypes...))
	if err := undeclaredKeysError(keys, levels); err != nil {
		return nil, err
	}
	if path := emptyValue(settings, "nats"); path != "" {
		return nil, fmt.Errorf("config key %s is empty: give it a value or remove it", path)
	}
	data, err := json.Marshal(settings)
	if err != nil {
		return nil, err
	}
	var auth natsAuth
	if err := json.Unmarshal(data, &auth); err != nil {
		return nil, fmt.Errorf("parse nats config: %w", err)
	}

	var options []natsclient.ClientOption
	if auth.CredentialsFile != nil {
		options = append(options, forKey("nats.credentials_file", natsclient.WithCredentialsFile(*auth.CredentialsFile)))
	}
	if auth.NKeySeedFile != nil {
		options = append(options, forKey("nats.nkey_seed_file", natsclient.WithNKeySeedFile(*auth.NKeySeedFile)))
	}
	if auth.TokenFile != nil {
		options = append(options, forKey("nats.token_file", tokenFile(*auth.TokenFile)))
	}
	if auth.TLS != nil {
		if auth.TLS.InsecureSkipVerify {
			return nil, errors.New("config key nats.tls.insecure_skip_verify is not supported: the client always verifies the " +
				"server; name the server's CA in nats.tls.ca_files")
		}
		if mtls := auth.TLS.MTLS; mtls.Enabled && (mtls.CertFile == "" || mtls.KeyFile == "") {
			return nil, errors.New("config key nats.tls.mtls.enabled is true: set nats.tls.mtls.cert_file and nats.tls.mtls.key_file")
		}
		options = append(options, forKey("nats.tls", clientTLS(*auth.TLS)))
	}
	return options, nil
}

// emptyValue returns the path of the first null or empty string in value, in
// key order, and "" when there is none. A template that filled in nothing must
// not turn a login or TLS off, or leave a file to be missed at the next start.
func emptyValue(value any, path string) string {
	switch value := value.(type) {
	case nil:
		return path
	case string:
		if value == "" {
			return path
		}
	case []any:
		for i, element := range value {
			if empty := emptyValue(element, fmt.Sprintf("%s[%d]", path, i)); empty != "" {
				return empty
			}
		}
	case map[string]any:
		for _, key := range slices.Sorted(maps.Keys(value)) {
			if empty := emptyValue(value[key], path+"."+key); empty != "" {
				return empty
			}
		}
	}
	return ""
}

// forKey is option with the configuration key that asked for it in its error.
func forKey(key string, option natsclient.ClientOption) natsclient.ClientOption {
	return func(c *natsclient.Client) error {
		if err := option(c); err != nil {
			return fmt.Errorf("config key %s: %w", key, err)
		}
		return nil
	}
}

// tokenFile logs in with the token in the file at path, less the white space
// around it: an editor ends the file with a newline.
func tokenFile(path string) natsclient.ClientOption {
	return func(c *natsclient.Client) error {
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if err := natsclient.WithToken(strings.TrimSpace(string(content)))(c); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		return nil
	}
}

func clientTLS(cfg security.ClientTLSConfig) natsclient.ClientOption {
	return func(c *natsclient.Client) error {
		tlsConfig, err := tlsutil.LoadClientTLSConfig(cfg)
		if err != nil {
			return err
		}
		return natsclient.WithTLSConfig(tlsConfig)(c)
	}
}
