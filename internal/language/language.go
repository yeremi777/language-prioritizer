package language

type Language struct {
	Code    string `json:"code"`
	Name    string `json:"name"`
	Variant string `json:"variant"`
}

var catalogue = []Language{
	{Code: "en", Name: "English"},
	{Code: "id-ID", Name: "Indonesian", Variant: "Indonesia"},
	{Code: "ja-JP", Name: "Japanese"},
	{Code: "nl-NL", Name: "Dutch", Variant: "Netherlands"},
	{Code: "yue-HK", Name: "Cantonese", Variant: "Hong Kong, Traditional Chinese"},
	{Code: "zh-CN", Name: "Mandarin", Variant: "Simplified Chinese"},
}
