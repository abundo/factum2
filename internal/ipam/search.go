package ipam

import (
	"net/netip"
	"sort"
	"strings"

	"github.com/abundo/factum2/models"
	"gorm.io/gorm"
)

// ForestSearch returns the prefix forest pruned to query. A node matches
// when every word in query appears in its prefix, description, status,
// role, comment, customer, VRF, route target, or namespace text. A match
// keeps its descendants so the operator can open it and allocate.
// Ancestors of a match stay, with
// siblings that do not match removed. vrfFilter nil is every VRF; a
// pointer to "" is default VRFs only; any other value is an exact VRF
// name, ignoring case.
func ForestSearch(db *gorm.DB, query string, vrfFilter *string) ([]TreeNode, error) {
	var namespaces []models.IpamNamespace
	if err := db.Order("name").Find(&namespaces).Error; err != nil {
		return nil, err
	}
	var vrfs []models.IpamVRF
	if err := db.Find(&vrfs).Error; err != nil {
		return nil, err
	}
	var prefixes []models.IpamPrefix
	if err := db.Find(&prefixes).Error; err != nil {
		return nil, err
	}

	byNS := map[uint][]models.IpamVRF{}
	for _, v := range vrfs {
		byNS[v.NamespaceID] = append(byNS[v.NamespaceID], v)
	}
	byVRF := map[uint][]models.IpamPrefix{}
	for _, p := range prefixes {
		byVRF[p.VRFID] = append(byVRF[p.VRFID], p)
	}
	customerNames, err := customerNamesFor(db, prefixes)
	if err != nil {
		return nil, err
	}

	words := searchWords(query)
	var roots []*searchBranch
	for _, ns := range namespaces {
		var kids []*searchBranch
		for _, v := range byNS[ns.ID] {
			if !vrfAllowed(v, vrfFilter) {
				continue
			}
			tree := nestPrefixes(byVRF[v.ID], v, ns, nil, customerNames)
			if v.IsDefault {
				kids = append(kids, tree...)
				continue
			}
			kids = append(kids, &searchBranch{
				node: vrfSearchNode(v, ns.ID, len(tree) > 0),
				text: joinText(v.Name, v.Description, v.RD, v.ImportRT, v.ExportRT, ns.Name, ns.Description),
				kids: tree,
			})
		}
		kids = sortSearchSiblings(kids)
		if isEmptyNamespace(&ns) {
			roots = append(roots, kids...)
			continue
		}
		roots = append(roots, &searchBranch{
			node: TreeNode{
				Key:   nodeKey("ns", ns.ID),
				Title: ns.Name,
				Type:  "namespace",
				Data: TreeNodeData{
					Kind:        "namespace",
					ID:          ns.ID,
					NamespaceID: ns.ID,
					Description: ns.Description,
				},
			},
			text: joinText(ns.Name, ns.Description),
			kids: kids,
		})
	}

	var out []TreeNode
	for _, r := range roots {
		kept := pruneSearch(r, words)
		if kept == nil {
			continue
		}
		out = append(out, kept.toNode())
	}
	return out, nil
}

func vrfAllowed(v models.IpamVRF, filter *string) bool {
	if filter == nil {
		return true
	}
	if strings.TrimSpace(*filter) == "" {
		return v.IsDefault
	}
	return strings.EqualFold(v.Name, strings.TrimSpace(*filter))
}

type searchBranch struct {
	node TreeNode
	text string
	kids []*searchBranch
}

func (b *searchBranch) toNode() TreeNode {
	n := b.node
	n.Lazy = false
	if len(b.kids) == 0 {
		n.Children = nil
		n.Expanded = false
		return n
	}
	n.Expanded = true
	n.Children = make([]TreeNode, len(b.kids))
	for i, k := range b.kids {
		n.Children[i] = k.toNode()
	}
	n.Data.ChildCount = len(n.Children)
	return n
}

func pruneSearch(n *searchBranch, words []string) *searchBranch {
	if textMatches(n.text, words) {
		return n
	}
	var kids []*searchBranch
	for _, c := range n.kids {
		if p := pruneSearch(c, words); p != nil {
			kids = append(kids, p)
		}
	}
	if len(kids) == 0 {
		return nil
	}
	cp := *n
	cp.kids = kids
	return &cp
}

func searchWords(q string) []string {
	return strings.Fields(strings.ToLower(q))
}

func textMatches(text string, words []string) bool {
	if len(words) == 0 {
		return true
	}
	hay := strings.ToLower(text)
	for _, w := range words {
		if !strings.Contains(hay, w) {
			return false
		}
	}
	return true
}

func joinText(parts ...string) string {
	return strings.Join(parts, " ")
}

func vrfSearchNode(v models.IpamVRF, nsID uint, hasChild bool) TreeNode {
	return TreeNode{
		Key:   nodeKey("vrf", v.ID),
		Title: v.Name,
		Type:  "vrf",
		Data: TreeNodeData{
			Kind:        "vrf",
			ID:          v.ID,
			NamespaceID: nsID,
			VRFID:       v.ID,
			VRFName:     v.Name,
			IsDefault:   v.IsDefault,
			Description: v.Description,
			ChildCount:  boolCount(hasChild),
			RD:          v.RD,
			ImportRT:    v.ImportRT,
			ExportRT:    v.ExportRT,
			Source:      v.Source,
			NetboxID:    v.NetboxID,
		},
	}
}

func nestPrefixes(rows []models.IpamPrefix, vrf models.IpamVRF, ns models.IpamNamespace, parent *netip.Prefix, customers map[uint]string) []*searchBranch {
	type item struct {
		row models.IpamPrefix
		p   netip.Prefix
	}
	all := make([]item, 0, len(rows))
	for _, a := range rows {
		p, err := ParsePrefix(a.Prefix)
		if err != nil {
			continue
		}
		all = append(all, item{row: a, p: p})
	}
	var out []*searchBranch
	for _, e := range all {
		if parent != nil {
			if !strictlyContains(*parent, e.p) {
				continue
			}
			between := false
			for _, o := range all {
				if o.row.ID == e.row.ID {
					continue
				}
				if strictlyContains(*parent, o.p) && strictlyContains(o.p, e.p) {
					between = true
					break
				}
			}
			if between {
				continue
			}
		} else {
			contained := false
			for _, o := range all {
				if o.row.ID == e.row.ID {
					continue
				}
				if strictlyContains(o.p, e.p) {
					contained = true
					break
				}
			}
			if contained {
				continue
			}
		}
		vrfLabel := vrf.Name
		if vrf.IsDefault {
			vrfLabel = ""
		}
		kids := nestPrefixes(rows, vrf, ns, &e.p, customers)
		node := allocNode(e.row, e.p, vrfLabel, len(kids) > 0, customers)
		node.Lazy = false
		customerName := ""
		if e.row.CustomerID != nil {
			customerName = customers[*e.row.CustomerID]
		}
		out = append(out, &searchBranch{
			node: node,
			text: joinText(e.row.Prefix, e.row.Description, e.row.Status, e.row.Role, e.row.Comment, customerName, vrf.Name, vrf.Description, vrf.RD, vrf.ImportRT, vrf.ExportRT, ns.Name, ns.Description),
			kids: kids,
		})
	}
	return sortSearchSiblings(out)
}

func sortSearchSiblings(nodes []*searchBranch) []*searchBranch {
	var pfx, vrfs, other []*searchBranch
	for _, n := range nodes {
		switch n.node.Type {
		case "allocated", "pool":
			pfx = append(pfx, n)
		case "vrf":
			vrfs = append(vrfs, n)
		default:
			other = append(other, n)
		}
	}
	sort.Slice(pfx, func(i, j int) bool {
		if pfx[i].node.Data.Family != pfx[j].node.Data.Family {
			return pfx[i].node.Data.Family < pfx[j].node.Data.Family
		}
		return pfx[i].node.Title < pfx[j].node.Title
	})
	sort.Slice(vrfs, func(i, j int) bool { return vrfs[i].node.Title < vrfs[j].node.Title })
	sort.Slice(other, func(i, j int) bool { return other[i].node.Title < other[j].node.Title })
	out := append(other, pfx...)
	return append(out, vrfs...)
}
