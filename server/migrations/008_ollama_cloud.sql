ALTER TABLE supplier_resources DROP CONSTRAINT supplier_resources_provider_check;
UPDATE supplier_resources SET provider='ollama_cloud' WHERE provider='ollama';
ALTER TABLE supplier_resources ADD CONSTRAINT supplier_resources_provider_check CHECK(provider IN
 ('openai','anthropic','gemini','antigravity','grok','kimi','deepseek','zhipu','minimax','opencode_go','command_code','cline','ollama_cloud','typesafe'));
