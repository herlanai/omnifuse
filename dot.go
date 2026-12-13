package omnifuse

import (
	"fmt"
	"strings"
)

// Use the same lookup rules as execution so that module-private providers
// and decorator chains appear on the correct edges. Never print values.
func (p *plan) dot(failure error) string {
	var b strings.Builder
	b.WriteString("digraph omnifuse {\n  rankdir=LR;\n")
	for _, c := range p.sites {
		fmt.Fprintf(&b, "  n%d [label=%q];\n", c.id, fmt.Sprintf("%s: %s %s", c.owner.name, c.kind, c.fn.Type()))
		for i, s := range c.inputs {
			entries := c.lookup(s.dep)
			if len(entries) == 0 && s.group == "" && !s.optional {
				fmt.Fprintf(&b, "  missing%d_%d [label=%q,color=red];\n  missing%d_%d -> n%d;\n", c.id, i, s.dep.String(), c.id, i, c.id)
			}
			for _, entry := range entries {
				fmt.Fprintf(&b, "  n%d -> n%d [label=%q];\n", entry.site.id, c.id, s.dep.String())
			}
		}
	}
	if failure != nil {
		fmt.Fprintf(&b, "  failure [label=%q,color=red];\n", failure.Error())
	}
	b.WriteString("}\n")
	return b.String()
}
