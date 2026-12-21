package sentence

// PlanSentence is a sentence exercise in a review plan.
type PlanSentence struct {
	Number  int    `json:"number"`
	Chinese string `json:"chinese"`
	Answer  string `json:"answer"`

	// Note 题面下方的一行说明（语体等），空则不显示。不传给判句模型。
	Note string `json:"note,omitempty"`
}
