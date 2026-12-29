package mcp

// Tie each closed facts object to its rule. A gap is a separate variant
// without evidence, expiry or measurements.
func websiteSchema(schema, props object) {
	props["facts"] = object{"type": "object"}
	props["rule"] = object{"type": "string", "enum": []string{"certificate-expiry", "domain-expiry", "https-settings", "response-headers", "dns-change", "content-change"}}
	digest := object{"type": "string", "pattern": "^[a-f0-9]{64}$"}
	flag := object{"type": "boolean"}
	options := []object{{"required": []string{"gapReason"}, "maxProperties": 5}}
	add := func(rules []string, fields object, required ...string) {
		options = append(options, object{
			"properties": object{
				"rule":  object{"enum": rules},
				"facts": object{"type": "object", "properties": fields, "required": required, "additionalProperties": false},
			},
			"required":      []string{"facts", "expiresAt", "evidenceRef"},
			"maxProperties": 7,
		})
	}
	add([]string{"certificate-expiry", "domain-expiry"}, object{"validUntil": object{"type": "integer", "minimum": 1, "maximum": 253402300799999}}, "validUntil")
	add([]string{"https-settings"}, object{"tls": object{"enum": []string{"1.3", "1.2", "1.1", "1.0", "none"}}}, "tls")
	add([]string{"response-headers"}, object{"hsts": flag, "csp": flag, "noSniff": flag}, "hsts", "csp", "noSniff")
	add([]string{"dns-change"}, object{"expected": digest, "observed": digest}, "expected", "observed")
	add([]string{"content-change"}, object{"expected": digest, "observed": digest, "optIn": object{"const": true}, "excludedSections": object{"type": "integer", "minimum": 0, "maximum": 8}}, "expected", "observed", "optIn", "excludedSections")
	schema["oneOf"] = options
}
