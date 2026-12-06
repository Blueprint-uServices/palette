// Package aletheia applies integrity violation patterns to selected native
// storage calls during Palette code generation.
package aletheia

import (
	"fmt"
	"go/token"
	"maps"
	"strings"

	"github.com/blueprint-uservices/blueprint/plugins/golang/gogen"
	"github.com/blueprint-uservices/palette/plugins/palette/storage"
	"github.com/blueprint-uservices/palette/plugins/palette/topology"
)

// Rule identifies the site whose behavior is replaced and a supporting site.
// Node selects a wired replica for RI-3 and EI-1, or the peer writer for Un-1.
type Rule struct {
	Pattern     string `json:"pattern"`
	Site        string `json:"site"`
	Peer        string `json:"peer"`
	Node        string `json:"node,omitempty"`
	DelayMS     int    `json:"delay_ms,omitempty"`
	UniqueField string `json:"unique_field,omitempty"`
	UniqueValue string `json:"unique_value,omitempty"`
}

// WithViolations registers site-specific realizers over the existing choices.
// Replica nodes must be declared by the caller's Blueprint wiring.
func WithViolations(options storage.Options, rules []Rule) (storage.Options, error) {
	if len(rules) == 0 {
		return options, nil
	}
	configured := options
	configured.Sites = make(map[string]storage.Choice, len(options.Sites))
	maps.Copy(configured.Sites, options.Sites)
	configured.Overrides = make(map[string]storage.SiteOverride, len(options.Overrides)+len(rules))
	maps.Copy(configured.Overrides, options.Overrides)

	for _, rule := range rules {
		if rule.Site == "" || rule.Peer == "" || rule.Site == rule.Peer {
			return options, fmt.Errorf("%s requires two different storage site IDs", rule.Pattern)
		}
		if _, exists := configured.Overrides[rule.Site]; exists {
			return options, fmt.Errorf("multiple storage overrides for %q", rule.Site)
		}
		if rule.DelayMS < 0 || rule.DelayMS > 60_000 || (rule.DelayMS != 0 && rule.Pattern != "RI-2") {
			return options, fmt.Errorf("invalid delay_ms for %s at %q", rule.Pattern, rule.Site)
		}
		override := storage.SiteOverride{Peer: rule.Peer}
		switch rule.Pattern {
		case "RI-1":
			override.Generate = omitCascade
		case "RI-2":
			override.CallsPeer = true
			override.Generate = func(site storage.SiteMethod) (storage.Method, error) {
				return withPeer(site, rule, "write", "read")
			}
		case "RI-3", "EI-1":
			if err := selectReplica(&configured, rule.Site, rule.Node); err != nil {
				return options, err
			}
			override.CallsPeer = true
			override.Generate = func(site storage.SiteMethod) (storage.Method, error) {
				return withPeer(site, rule, "read", "read")
			}
		case "Un-1":
			if !token.IsIdentifier(rule.UniqueField) || !token.IsExported(rule.UniqueField) || rule.UniqueValue == "" {
				return options, fmt.Errorf("Un-1 needs an exported unique_field and a non-empty unique_value")
			}
			if _, exists := configured.Overrides[rule.Peer]; exists {
				return options, fmt.Errorf("multiple storage overrides for %q", rule.Peer)
			}
			if err := selectReplica(&configured, rule.Peer, rule.Node); err != nil {
				return options, err
			}
			configured.Overrides[rule.Peer] = storage.SiteOverride{Generate: func(site storage.SiteMethod) (storage.Method, error) {
				return conflictingWrite(site, rule)
			}}
			override.CallsPeer = true
			override.Generate = func(site storage.SiteMethod) (storage.Method, error) {
				return withPeer(site, rule, "write", "write")
			}
		default:
			return options, fmt.Errorf("unknown Aletheia pattern %q", rule.Pattern)
		}
		configured.Overrides[rule.Site] = override
	}
	return configured, nil
}

func selectReplica(options *storage.Options, site, node string) error {
	if node == "" {
		return fmt.Errorf("storage site %q requires an explicitly wired replica node", site)
	}
	choice := options.Sites[site]
	choice.Node = node
	options.Sites[site] = choice
	return nil
}

func omitCascade(site storage.SiteMethod) (storage.Method, error) {
	if err := checkPair(site, "delete", "delete"); err != nil {
		return storage.Method{}, err
	}
	body, err := gogen.ExecuteTemplate("AletheiaOmitCascade", omitCascadeTemplate, struct{}{})
	return storage.Method{Body: body}, err
}

func withPeer(site storage.SiteMethod, rule Rule, operation, peerOperation string) (storage.Method, error) {
	if err := checkPair(site, operation, peerOperation); err != nil {
		return storage.Method{}, err
	}
	args := struct {
		Pattern, Receiver, Peer, KeyPrefix, Native string
		DelayMS                                    int
	}{
		Pattern: rule.Pattern, Receiver: site.PeerReceiver, Peer: site.Peer.Site,
		KeyPrefix: site.Peer.Site + ":", Native: site.Native.Body, DelayMS: rule.DelayMS,
	}
	body, err := gogen.ExecuteTemplate("AletheiaStorageOverride", peerTemplate, args)
	method := site.Native
	method.Body = body
	if rule.DelayMS > 0 {
		method.Imports = append(method.Imports, "time")
	}
	return method, err
}

func checkPair(site storage.SiteMethod, operation, peerOperation string) error {
	if site.Operation.System == "cache" || site.Peer.System == "cache" {
		return fmt.Errorf("integrity pattern requires database sites")
	}
	if site.Operation.Store == site.Peer.Store && site.Operation.Collection == site.Peer.Collection {
		return fmt.Errorf("integrity pattern requires different datastore locations")
	}
	if operationKind(site.Operation.Operation) != operation || operationKind(site.Peer.Operation) != peerOperation {
		return fmt.Errorf("requires %s at the selected site and %s at its peer %q", operation, peerOperation, site.Peer.Site)
	}
	return nil
}

func operationKind(name string) string {
	name = strings.ToLower(name)
	switch name {
	case "query", "select", "findone":
		return "read"
	case "insert", "insertone":
		return "write"
	case "deleteone":
		return "delete"
	default:
		return name
	}
}

func conflictingWrite(site storage.SiteMethod, rule Rule) (storage.Method, error) {
	op := site.Operation
	if site.Interface != "NoSQLDatabase" || operationKind(op.Operation) != "write" {
		return storage.Method{}, fmt.Errorf("Un-1 requires a Blueprint NoSQL write at %q", op.Site)
	}
	keyField := "ID"
	keyTag := op.Key
	if keyTag != "_id" {
		if !token.IsIdentifier(keyTag) {
			return storage.Method{}, fmt.Errorf("invalid BSON key field %q", keyTag)
		}
		keyField = strings.ToUpper(keyTag[:1]) + keyTag[1:]
		if keyField[0] == '_' {
			keyField = "Field" + keyField
		}
		keyTag = keyField
	}
	if keyField == rule.UniqueField {
		return storage.Method{}, fmt.Errorf("unique_field must differ from the record key at %q", op.Site)
	}
	args := struct {
		topology.StorageOperation
		KeyField, KeyTag, UniqueField, UniqueTag, UniqueValue string
	}{
		StorageOperation: op, KeyField: keyField, KeyTag: `bson:"` + keyTag + `"`,
		UniqueField: rule.UniqueField, UniqueTag: `bson:"` + rule.UniqueField + `"`, UniqueValue: rule.UniqueValue,
	}
	body, err := gogen.ExecuteTemplate("AletheiaConflictingWrite", conflictingWriteTemplate, args)
	return storage.Method{Imports: []string{"encoding/hex"}, Body: body}, err
}
