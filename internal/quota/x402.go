package quota

// PublicPrice returns the price in US cents of a tool on the configured x402
// host, separate from the credits charged by the personal workspace. Use the
// canonical tool name, not its credit operation: multiple tools can share an
// operation (notably routes_eta and routes_nearest).
//
// Unreviewed tools retain their existing price, including the public one-cent
// minimum. This function does not determine eligibility for public payment.
func PublicPrice(tool, operation string) int {
	switch tool {
	case "text_classify":
		return 2
	case "text_summarise":
		return 3
	case "text_translate":
		return 4
	case "text_extract", "places_search", "places_nearby":
		return 10
	case "routes_eta":
		return 4
	case "routes_directions":
		return 5
	case "routes_nearest":
		return 15
	case "web_search", "web_images":
		return 3
	default:
		return max(1, OperationCost(operation))
	}
}
