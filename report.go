package hevcau

import (
	"fmt"
	"strings"
)

func nalTypeName(typ uint8) string {
	switch typ {
	case 0:
		return "TRAIL_N"
	case 1:
		return "TRAIL_R"
	case 2:
		return "TSA_N"
	case 3:
		return "TSA_R"
	case 4:
		return "STSA_N"
	case 5:
		return "STSA_R"
	case 6:
		return "RADL_N"
	case 7:
		return "RADL_R"
	case 8:
		return "RASL_N"
	case 9:
		return "RASL_R"
	case 16:
		return "BLA_W_LP"
	case 17:
		return "BLA_W_RADL"
	case 18:
		return "BLA_N_LP"
	case 19:
		return "IDR_W_RADL"
	case 20:
		return "IDR_N_LP"
	case 21:
		return "CRA_NUT"
	case nalTypeVPS:
		return "VPS"
	case nalTypeSPS:
		return "SPS"
	case nalTypePPS:
		return "PPS"
	case nalTypeAUD:
		return "AUD"
	case nalTypeEOS:
		return "EOS"
	case nalTypeEOB:
		return "EOB"
	case 38:
		return "FD"
	case nalTypePrefixSEI:
		return "PREFIX_SEI"
	case nalTypeSuffixSEI:
		return "SUFFIX_SEI"
	default:
		return fmt.Sprintf("NAL_TYPE_%d", typ)
	}
}

func describeNAL(n *NALUnit) string {
	base := fmt.Sprintf("#%d %s", n.Index, nalTypeName(n.Type))
	if !n.IsVCL() {
		if n.ParseErr != nil {
			base += " [header error]"
		}
		return base
	}
	h := n.Slice
	if h == nil {
		return base + " [header error]"
	}
	dep := "indep"
	if h.Dependent {
		dep = "dep"
	}
	state := ""
	if !h.Complete {
		state = " [incomplete]"
	}
	return fmt.Sprintf("%s first=%d addr=%d %s pps=%d%s",
		base, boolInt(h.First), h.Address, dep, h.PPSID, state)
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func formatNALOrder(nals []*NALUnit) string {
	var parts []string
	for _, n := range nals {
		parts = append(parts, describeNAL(n))
	}
	return strings.Join(parts, " | ")
}

func formatIssues(issues []Issue, indent string) string {
	if len(issues) == 0 {
		return indent + "none\n"
	}
	var b strings.Builder
	for _, issue := range issues {
		fmt.Fprintf(&b, "%s- [%s] %s\n", indent, issue.Kind, issue.String())
	}
	return b.String()
}

// FormatReport renders the pre- and post-fix NAL order for every access unit.
func FormatReport(s *Stream) string {
	var b strings.Builder
	framing := "length-prefixed"
	if s.Framing == FramingAnnexB {
		framing = "Annex B"
	} else if s.LengthSize > 0 {
		framing = fmt.Sprintf("length-prefixed (%d-byte lengths)", s.LengthSize)
	}
	fmt.Fprintf(&b, "input: %s, %d NAL unit%s, %d access unit%s\n",
		framing, len(s.NALs), pluralSuffix(len(s.NALs)), len(s.AUs), pluralSuffix(len(s.AUs)))
	if len(s.ParseIssues) > 0 {
		fmt.Fprintf(&b, "header parse issues: %d\n", len(s.ParseIssues))
	}

	for _, au := range s.AUs {
		fmt.Fprintf(&b, "\nAU #%d (%d NAL units)\n", au.Index, len(au.NALs))
		fmt.Fprintf(&b, "  before: %s\n", formatNALOrder(au.NALs))
		fmt.Fprintf(&b, "  after : %s\n", formatNALOrder(au.Ordered))
		if au.Changed {
			b.WriteString("  reordered: yes\n")
		} else {
			b.WriteString("  reordered: no\n")
		}
		if len(au.BeforeIssues) > 0 {
			fmt.Fprintf(&b, "  dependency issues before:\n%s", formatIssues(au.BeforeIssues, "    "))
		}
		if len(au.AfterIssues) > 0 {
			fmt.Fprintf(&b, "  dependency issues after:\n%s", formatIssues(au.AfterIssues, "    "))
		}
	}

	if len(s.ParseIssues) > 0 {
		b.WriteString("\nheader parse issues:\n")
		for _, issue := range s.ParseIssues {
			fmt.Fprintf(&b, "  - NAL #%d: %s\n", issue.NALIndex, issue.Message)
		}
	}
	after := s.AfterIssues()
	fmt.Fprintf(&b, "\nresult: %d reordered access unit(s), %d unresolved issue(s)\n",
		changedAUs(s), len(after))
	return b.String()
}

func changedAUs(s *Stream) int {
	n := 0
	for _, au := range s.AUs {
		if au.Changed {
			n++
		}
	}
	return n
}

func pluralSuffix(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}
