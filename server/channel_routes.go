package main

// Fixed upstream destinations from Sub2API's platform catalog. Clients select
// a mode and protocol, never a server-side request destination.
type channelRoutes map[string]map[string]map[string]string

var routesByChannel = channelRoutes{
	"ollama_cloud": {
		"ollama_legacy":  {"anthropic": "https://ollama.com", "chat_completions": "https://ollama.com/v1", "responses": "https://ollama.com/v1"},
		"ollama_credits": {"anthropic": "https://ollama.com", "chat_completions": "https://ollama.com/v1", "responses": "https://ollama.com/v1"},
	},
	"kimi":         {"payg": {"anthropic": "https://api.moonshot.cn/anthropic", "chat_completions": "https://api.moonshot.cn/v1", "responses": "https://api.moonshot.cn/v1"}, "coding": {"anthropic": "https://api.kimi.com/coding", "chat_completions": "https://api.kimi.com/coding/v1", "responses": "https://api.kimi.com/coding/v1"}},
	"zhipu":        {"payg": {"anthropic": "https://open.bigmodel.cn/api/anthropic", "chat_completions": "https://open.bigmodel.cn/api/paas/v4"}, "coding": {"anthropic": "https://open.bigmodel.cn/api/anthropic", "chat_completions": "https://open.bigmodel.cn/api/coding/paas/v4"}},
	"deepseek":     {"payg": {"anthropic": "https://api.deepseek.com/anthropic", "chat_completions": "https://api.deepseek.com", "responses": "https://api.deepseek.com"}},
	"minimax":      {"payg": {"anthropic": "https://api.minimaxi.com/anthropic", "chat_completions": "https://api.minimaxi.com/v1", "responses": "https://api.minimaxi.com/v1"}, "coding": {"anthropic": "https://api.minimaxi.com/anthropic", "chat_completions": "https://api.minimaxi.com/v1", "responses": "https://api.minimaxi.com/v1"}},
	"opencode_go":  {"go": {"anthropic": "https://opencode.ai/zen/go", "chat_completions": "https://opencode.ai/zen/go/v1", "responses": "https://opencode.ai/zen/go/v1"}, "zen": {"anthropic": "https://opencode.ai/zen", "chat_completions": "https://opencode.ai/zen/v1", "responses": "https://opencode.ai/zen/v1"}},
	"command_code": {"payg": {"anthropic": "https://api.commandcode.ai/provider", "chat_completions": "https://api.commandcode.ai/provider/v1", "responses": "https://api.commandcode.ai/provider/v1"}},
	"cline":        {"payg": {"chat_completions": "https://api.cline.bot/api/v1"}},
}
var singleEndpoints = map[string]string{
	"openai": "https://api.openai.com", "anthropic": "https://api.anthropic.com",
	"gemini": "https://generativelanguage.googleapis.com", "typesafe": "https://api.typesafe.ai",
	"grok": "https://api.x.ai/v1",
}

func keyCredentials(provider, mode, protocol, key string) (map[string]any, bool) {
	out := map[string]any{"api_key": key}
	modes := routesByChannel[provider]
	if modes == nil {
		endpoint, ok := singleEndpoints[provider]
		if !ok || protocol != "" && protocol != "adaptive" {
			return nil, false
		}
		out["base_url"] = endpoint
		return out, true
	}
	if mode == "" || mode == "api_key" {
		mode = "payg"
		if provider == "ollama_cloud" {
			mode = "ollama_legacy"
		}
		if provider == "opencode_go" {
			mode = "go"
		}
	}
	urls, ok := modes[mode]
	if !ok {
		return nil, false
	}
	if protocol == "" {
		protocol = "adaptive"
	}
	out["account_mode"] = mode
	out["api_protocol"] = protocol
	if protocol == "adaptive" {
		out["api_base_urls"] = urls
		out["base_url"] = urls["chat_completions"]
	} else if url, ok := urls[protocol]; ok {
		out["base_url"] = url
	} else {
		return nil, false
	}
	return out, true
}

// Matches the Ollama Cloud whitelist in the deployed Sub2API catalog.
var ollamaModels = []string{"nemotron-3-super", "glm-5.3", "gpt-oss:120b", "glm-5.3-flash", "kimi-k2.6", "kimi-k3", "deepseek-v4.1-flash", "minimax-m2.7", "mistral-large-3:675b", "glm-5.1", "glm-5.2", "gpt-oss:20b", "qwen3.5:397b", "kimi-k2.7-code", "nemotron-3-nano:30b", "minimax-m3", "gemma4:31b", "nemotron-3-ultra", "deepseek-v4-flash:0731", "deepseek-v4-pro:0813"}
