package iam

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclwrite"
	"github.com/zclconf/go-cty/cty"
)

var instanceKeyIndex = regexp.MustCompile(`\[(?:"(?:[^"\\]|\\.)*"|\d+)\]`)

// CodeAddress drops the count/for_each instance keys from a Terraform
// address, leaving the one the code declares.
func CodeAddress(address string) string {
	return instanceKeyIndex.ReplaceAllString(address, "")
}

// instanceAddress builds the address of one instance in a raw state file,
// written the way Terraform writes it in a plan.
func instanceAddress(module, typ, name string, key interface{}) string {
	addr := typ + "." + name
	if module != "" {
		addr = module + "." + addr
	}
	switch k := key.(type) {
	case string:
		addr += indexText(cty.StringVal(k))
	case float64:
		addr += "[" + strconv.FormatInt(int64(k), 10) + "]"
	}
	return addr
}

func indexText(key cty.Value) string {
	return "[" + string(hclwrite.TokensForValue(key).Bytes()) + "]"
}

// Move is a `moved` block: the address a resource or module had, and the one
// it has now.
type Move struct {
	// Module is the module declaring it, without instance keys: "module.a."
	// or "". From and To are relative to it.
	Module, From, To string
}

// apply returns what address became, or false when the block isn't about it.
func (m Move) apply(address string) (string, bool) {
	rest := address
	for _, step := range strings.SplitAfter(m.Module, ".") {
		var ok bool
		if rest, ok = strings.CutPrefix(rest, strings.TrimSuffix(step, ".")); !ok {
			return "", false
		}
		if key := instanceKeyIndex.FindStringIndex(rest); key != nil && key[0] == 0 {
			rest = rest[key[1]:]
		}
		if strings.HasSuffix(step, ".") {
			if rest, ok = strings.CutPrefix(rest, "."); !ok {
				return "", false
			}
		}
	}
	tail, ok := cutAddress(rest, m.From)
	return address[:len(address)-len(rest)] + m.To + tail, ok
}

// MovedAddress follows moves from the address in a state to today's.
func MovedAddress(address string, moves []Move) string {
	for range moves { // a chain is at most as long as the list
		next := address
		for _, m := range moves {
			if to, ok := m.apply(address); ok {
				next = to
				break
			}
		}
		if next == address {
			break
		}
		address = next
	}
	return address
}

// cutAddress returns what follows from in address: the end, a member of the
// module, or the instance key of a block moved whole.
func cutAddress(address, from string) (string, bool) {
	rest, ok := strings.CutPrefix(address, from)
	if !ok || (rest != "" && rest[0] != '.' && rest[0] != '[') {
		return "", false
	}
	return rest, true
}

// addressOf writes a moved block's from or to as an address, or "".
func addressOf(expr hcl.Expression) string {
	traversal, diags := hcl.AbsTraversalForExpr(expr)
	if diags.HasErrors() {
		return ""
	}
	var b strings.Builder
	for _, step := range traversal {
		switch s := step.(type) {
		case hcl.TraverseRoot:
			b.WriteString(s.Name)
		case hcl.TraverseAttr:
			b.WriteString("." + s.Name)
		case hcl.TraverseIndex:
			b.WriteString(indexText(s.Key))
		}
	}
	return b.String()
}

func nonEmpty(values ...string) []string {
	var out []string
	for _, v := range values {
		if v != "" {
			out = append(out, v)
		}
	}
	return out
}
