package admin

func init() {
	settingGroups = append(settingGroups, settingGroup{
		Name:  "x402",
		Does:  "Public machine access and incoming x402 payments, plus the servers that wallet clients can call. Environment variables take precedence. The normal /tools, MCP and API interfaces remain available on the primary host.",
		Needs: nil,
		Vars:  []string{"X402_HOST", "X402_PAY_TO", "X402_NETWORK", "X402_VERSION", "X402_SERVERS"},
	})
}
