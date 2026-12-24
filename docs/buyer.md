# 买家调用指南

先向管理员确认接口地址、可用模型和价格。TokenShop 的登录密码只用于登录，调用模型需要单独的 API 令牌。

## 选择入口

- **通过 New API 购买额度**　登录 New API，在令牌管理中创建个人令牌。选择管理员开放的分组，确认倍率和额度。自动托售渠道的组名类似 `ts_12_34`。找不到分组时，请管理员核对上架状态和分组权限。
- **直接使用 Sub2API**　使用管理员为你分配的 Sub2API 地址和专属密钥，确认该组支持的模型与额度。此路径不使用 New API 令牌。

## 验证一次调用

以下 Bash 示例适用于支持 OpenAI Chat Completions 的入口。将地址替换为包含 `/v1` 的实际接口前缀，并填写已开放的模型名。请求可能产生费用。

```bash
BASE_URL='https://api.example.com/v1'
MODEL='your-model'
read -rs -p 'API Key: ' API_KEY; echo
curl -sS "$BASE_URL/chat/completions" \
  -H "Authorization: Bearer $API_KEY" \
  -H 'Content-Type: application/json' \
  -d "{\"model\":\"$MODEL\",\"messages\":[{\"role\":\"user\",\"content\":\"Hi\"}],\"max_tokens\":16}"
unset API_KEY
```

检查响应中的模型与回复，再到签发令牌的平台查看用量。若鉴权失败，先核对地址与令牌是否来自同一平台。若提示无可用渠道，确认模型拼写和分组，向管理员提供请求时间、请求编号及脱敏错误信息。不要发送完整密钥。
