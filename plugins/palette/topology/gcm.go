package topology

type LinkInfo struct {
	Target            string  `json:"link"`
	IsProbabilityLink bool    `json:"is_probability"`
	Probability       float64 `json:"probability"`
}

type CausalNode struct {
	Name    string     `json:"name"`
	Service string     `json:"service"`
	Links   []LinkInfo `json:"causallinks"`
}
