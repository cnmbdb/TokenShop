ALTER TABLE supplier_resources DROP CONSTRAINT supplier_resources_provider_check,
 ADD CONSTRAINT supplier_resources_provider_check CHECK(provider IN
 ('openai','anthropic','gemini','antigravity','grok','kimi','deepseek','zhipu','minimax','opencode_go','command_code','cline','ollama','typesafe'));
