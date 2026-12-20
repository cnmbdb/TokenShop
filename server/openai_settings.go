package main

type openAISettings struct {
	Video, Fingerprint, Compact string
	Sizes                       []string
}

func (s openAISettings) extra(oauth bool) (map[string]any, bool) {
	out := map[string]any{}
	switch s.Compact {
	case "", "auto":
	case "force_on", "force_off":
		out["openai_compact_mode"] = s.Compact
	default:
		return nil, false
	}
	switch s.Video {
	case "", "inherit":
	case "enabled", "disabled":
		if !oauth {
			return nil, false
		}
		out["codex_video_read_bridge"] = s.Video == "enabled"
	default:
		return nil, false
	}
	switch s.Fingerprint {
	case "", "off":
	case "device", "session", "full":
		if !oauth {
			return nil, false
		}
		out["codex_fingerprint_mode"] = s.Fingerprint
	default:
		return nil, false
	}
	seen := map[string]bool{}
	for _, v := range s.Sizes {
		if seen[v] || (v != "1K" && v != "2K" && v != "4K") {
			return nil, false
		}
		seen[v] = true
	}
	if s.Sizes != nil && len(seen) == 0 {
		return nil, false
	}
	if len(seen) > 0 && len(seen) < 3 {
		out["openai_image_size_tiers"] = s.Sizes
	}
	return out, true
}
