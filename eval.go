package flags

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// User represents the user context for flag evaluation.
type User struct {
	Key        string
	Attributes map[string]interface{}
}

type evalFlagConfig struct {
	Key          string
	FlagType     string
	On           bool
	Variations   []interface{}
	OffVariation int
	Fallthrough  rolloutOrVar
	Targets      []target
	Rules        []rule
	Prerequisites []prereqConfig
}

type target struct {
	Variation int      `json:"variation"`
	Values    []string `json:"values"`
}

type rule struct {
	Description string       `json:"description"`
	Clauses     []clause     `json:"clauses"`
	Variation   *int         `json:"variation,omitempty"`
	Rollout     *rollout     `json:"rollout,omitempty"`
}

type clause struct {
	Attribute string        `json:"attribute"`
	Op        string        `json:"op"`
	Values    []interface{} `json:"values"`
	Negate    bool          `json:"negate"`
}

type rolloutOrVar struct {
	Variation *int    `json:"variation,omitempty"`
	Rollout   *rollout `json:"rollout,omitempty"`
}

type rollout struct {
	Variations []weightedVariation `json:"variations"`
	BucketBy   string              `json:"bucket_by,omitempty"`
}

type weightedVariation struct {
	Variation int `json:"variation"`
	Weight    int `json:"weight"`
}

type prereqConfig struct {
	FlagKey   string `json:"flag_key"`
	Variation int    `json:"variation"`
}

type evalResult struct {
	Value          interface{}
	VariationIndex int
	Reason         string
}

// buildEvalConfig converts a FlagConfig from the API response into an evalFlagConfig.
func buildEvalConfig(fc FlagConfig) evalFlagConfig {
	ec := evalFlagConfig{
		Key:      fc.Key,
		FlagType: fc.FlagType,
	}

	json.Unmarshal(fc.Variations, &ec.Variations)

	if fc.Config != nil {
		ec.On = fc.Config.On
		ec.OffVariation = fc.Config.OffVariation
		json.Unmarshal(fc.Config.Fallthrough, &ec.Fallthrough)
		json.Unmarshal(fc.Config.Targets, &ec.Targets)
		json.Unmarshal(fc.Config.Prerequisites, &ec.Prerequisites)

		var rules []rule
		json.Unmarshal(fc.Config.Rules, &rules)
		ec.Rules = rules
	}

	return ec
}

// evaluate evaluates a flag for a given user.
func evaluate(ec evalFlagConfig, user User, getter func(key string) *evalFlagConfig) evalResult {
	// 1. Flag is off
	if !ec.On {
		return resultFromVar(ec, ec.OffVariation, "OFF")
	}

	// 2. Prerequisites
	if getter != nil {
		for _, prereq := range ec.Prerequisites {
			pfc := getter(prereq.FlagKey)
			if pfc == nil {
				return resultFromVar(ec, ec.OffVariation, "PREREQUISITE_FAILED")
			}
			pr := evaluate(*pfc, user, getter)
			if pr.VariationIndex != prereq.Variation {
				return resultFromVar(ec, ec.OffVariation, "PREREQUISITE_FAILED")
			}
		}
	}

	// 3. Individual targets
	for _, t := range ec.Targets {
		for _, key := range t.Values {
			if key == user.Key {
				return resultFromVar(ec, t.Variation, "TARGET_MATCH")
			}
		}
	}

	// 4. Rules
	for _, r := range ec.Rules {
		if matchAllClauses(r.Clauses, user) {
			v := resolveRuleVariation(r, ec.Key, user)
			if v >= 0 && v < len(ec.Variations) {
				return resultFromVar(ec, v, "RULE_MATCH")
			}
		}
	}

	// 5. Fallthrough
	v := resolveRolloutOrVar(ec.Fallthrough, ec.Key, user)
	return resultFromVar(ec, v, "FALLTHROUGH")
}

func resultFromVar(ec evalFlagConfig, idx int, reason string) evalResult {
	var value interface{}
	if idx >= 0 && idx < len(ec.Variations) {
		value = ec.Variations[idx]
	}
	return evalResult{Value: value, VariationIndex: idx, Reason: reason}
}

func matchAllClauses(clauses []clause, user User) bool {
	for _, c := range clauses {
		if !matchClause(c, user) {
			return false
		}
	}
	return true
}

func matchClause(c clause, user User) bool {
	result := matchClauseInner(c, user)
	if c.Negate {
		return !result
	}
	return result
}

func matchClauseInner(c clause, user User) bool {
	userValue := getUserAttribute(user, c.Attribute)
	if userValue == nil {
		return false
	}

	switch c.Op {
	case "in":
		return opIn(userValue, c.Values)
	case "notIn":
		return !opIn(userValue, c.Values)
	case "eq":
		return opIn(userValue, c.Values)
	case "neq":
		return !opIn(userValue, c.Values)
	case "contains":
		return opStringMatch(userValue, c.Values, strings.Contains)
	case "startsWith":
		return opStringMatch(userValue, c.Values, strings.HasPrefix)
	case "endsWith":
		return opStringMatch(userValue, c.Values, strings.HasSuffix)
	case "matches":
		return opMatches(userValue, c.Values)
	case "gt":
		return opNumCompare(userValue, c.Values, func(a, b float64) bool { return a > b })
	case "gte":
		return opNumCompare(userValue, c.Values, func(a, b float64) bool { return a >= b })
	case "lt":
		return opNumCompare(userValue, c.Values, func(a, b float64) bool { return a < b })
	case "lte":
		return opNumCompare(userValue, c.Values, func(a, b float64) bool { return a <= b })
	default:
		return false
	}
}

func getUserAttribute(user User, attr string) interface{} {
	if attr == "key" {
		return user.Key
	}
	if user.Attributes == nil {
		return nil
	}
	return user.Attributes[attr]
}

func opIn(userValue interface{}, values []interface{}) bool {
	uStr := toString(userValue)
	for _, v := range values {
		if uStr == toString(v) {
			return true
		}
	}
	return false
}

func opStringMatch(userValue interface{}, values []interface{}, fn func(string, string) bool) bool {
	uStr := toString(userValue)
	for _, v := range values {
		if fn(uStr, toString(v)) {
			return true
		}
	}
	return false
}

func opMatches(userValue interface{}, values []interface{}) bool {
	uStr := toString(userValue)
	for _, v := range values {
		matched, err := regexp.MatchString(toString(v), uStr)
		if err == nil && matched {
			return true
		}
	}
	return false
}

func opNumCompare(userValue interface{}, values []interface{}, cmp func(float64, float64) bool) bool {
	uNum, ok := toFloat64(userValue)
	if !ok {
		return false
	}
	for _, v := range values {
		vNum, ok := toFloat64(v)
		if ok && cmp(uNum, vNum) {
			return true
		}
	}
	return false
}

func resolveRuleVariation(r rule, flagKey string, user User) int {
	if r.Variation != nil {
		return *r.Variation
	}
	if r.Rollout != nil {
		return resolveRollout(*r.Rollout, flagKey, user)
	}
	return 0
}

func resolveRolloutOrVar(rov rolloutOrVar, flagKey string, user User) int {
	if rov.Variation != nil {
		return *rov.Variation
	}
	if rov.Rollout != nil {
		return resolveRollout(*rov.Rollout, flagKey, user)
	}
	return 0
}

func resolveRollout(r rollout, flagKey string, user User) int {
	bucketBy := r.BucketBy
	if bucketBy == "" {
		bucketBy = "key"
	}

	var bucketKey string
	if bucketBy == "key" {
		bucketKey = user.Key
	} else if user.Attributes != nil {
		if v, ok := user.Attributes[bucketBy]; ok {
			bucketKey = toString(v)
		}
	}
	if bucketKey == "" {
		bucketKey = user.Key
	}

	bucket := bucketUser(flagKey, bucketKey)
	cumulative := 0
	for _, wv := range r.Variations {
		cumulative += wv.Weight
		if bucket < cumulative {
			return wv.Variation
		}
	}
	if len(r.Variations) > 0 {
		return r.Variations[len(r.Variations)-1].Variation
	}
	return 0
}

func toString(v interface{}) string {
	if v == nil {
		return ""
	}
	switch val := v.(type) {
	case string:
		return val
	case float64:
		if val == float64(int64(val)) {
			return fmt.Sprintf("%d", int64(val))
		}
		return fmt.Sprintf("%g", val)
	case int:
		return fmt.Sprintf("%d", val)
	case bool:
		if val {
			return "true"
		}
		return "false"
	default:
		return fmt.Sprintf("%v", val)
	}
}

func toFloat64(v interface{}) (float64, bool) {
	switch val := v.(type) {
	case float64:
		return val, true
	case int:
		return float64(val), true
	case string:
		var f float64
		_, err := fmt.Sscanf(val, "%f", &f)
		return f, err == nil
	default:
		return 0, false
	}
}

// MurmurHash3 (32-bit) for consistent bucketing
const (
	murmurC1   = 0xcc9e2d51
	murmurC2   = 0x1b873593
	murmurSeed = 0
	numBuckets = 100000
)

func bucketUser(flagKey, userKey string) int {
	key := flagKey + "." + userKey
	h := murmur3_32([]byte(key))
	return int(h % numBuckets)
}

func murmur3_32(data []byte) uint32 {
	h := uint32(murmurSeed)
	length := len(data)
	nblocks := length / 4

	for i := 0; i < nblocks; i++ {
		k := uint32(data[i*4]) |
			uint32(data[i*4+1])<<8 |
			uint32(data[i*4+2])<<16 |
			uint32(data[i*4+3])<<24

		k *= murmurC1
		k = (k << 15) | (k >> 17)
		k *= murmurC2

		h ^= k
		h = (h << 13) | (h >> 19)
		h = h*5 + 0xe6546b64
	}

	tail := data[nblocks*4:]
	var k1 uint32
	switch len(tail) {
	case 3:
		k1 ^= uint32(tail[2]) << 16
		fallthrough
	case 2:
		k1 ^= uint32(tail[1]) << 8
		fallthrough
	case 1:
		k1 ^= uint32(tail[0])
		k1 *= murmurC1
		k1 = (k1 << 15) | (k1 >> 17)
		k1 *= murmurC2
		h ^= k1
	}

	h ^= uint32(length)
	h ^= h >> 16
	h *= 0x85ebca6b
	h ^= h >> 13
	h *= 0xc2b2ae35
	h ^= h >> 16

	return h
}
