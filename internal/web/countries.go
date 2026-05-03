package web

import (
	"strings"
	"unicode"
)

type CountryOption struct {
	Code   string
	NameEN string
	NameZH string
}

var countryOptions = []CountryOption{
	{Code: "AE", NameEN: "United Arab Emirates", NameZH: "阿联酋"},
	{Code: "AR", NameEN: "Argentina", NameZH: "阿根廷"},
	{Code: "AT", NameEN: "Austria", NameZH: "奥地利"},
	{Code: "AU", NameEN: "Australia", NameZH: "澳大利亚"},
	{Code: "BE", NameEN: "Belgium", NameZH: "比利时"},
	{Code: "BG", NameEN: "Bulgaria", NameZH: "保加利亚"},
	{Code: "BR", NameEN: "Brazil", NameZH: "巴西"},
	{Code: "CA", NameEN: "Canada", NameZH: "加拿大"},
	{Code: "CH", NameEN: "Switzerland", NameZH: "瑞士"},
	{Code: "CL", NameEN: "Chile", NameZH: "智利"},
	{Code: "CN", NameEN: "China", NameZH: "中国大陆"},
	{Code: "CO", NameEN: "Colombia", NameZH: "哥伦比亚"},
	{Code: "CZ", NameEN: "Czechia", NameZH: "捷克"},
	{Code: "DE", NameEN: "Germany", NameZH: "德国"},
	{Code: "DK", NameEN: "Denmark", NameZH: "丹麦"},
	{Code: "EG", NameEN: "Egypt", NameZH: "埃及"},
	{Code: "ES", NameEN: "Spain", NameZH: "西班牙"},
	{Code: "FI", NameEN: "Finland", NameZH: "芬兰"},
	{Code: "FR", NameEN: "France", NameZH: "法国"},
	{Code: "GB", NameEN: "United Kingdom", NameZH: "英国"},
	{Code: "GR", NameEN: "Greece", NameZH: "希腊"},
	{Code: "HK", NameEN: "Hong Kong", NameZH: "中国香港"},
	{Code: "HU", NameEN: "Hungary", NameZH: "匈牙利"},
	{Code: "ID", NameEN: "Indonesia", NameZH: "印度尼西亚"},
	{Code: "IE", NameEN: "Ireland", NameZH: "爱尔兰"},
	{Code: "IL", NameEN: "Israel", NameZH: "以色列"},
	{Code: "IN", NameEN: "India", NameZH: "印度"},
	{Code: "IT", NameEN: "Italy", NameZH: "意大利"},
	{Code: "JP", NameEN: "Japan", NameZH: "日本"},
	{Code: "KR", NameEN: "South Korea", NameZH: "韩国"},
	{Code: "LU", NameEN: "Luxembourg", NameZH: "卢森堡"},
	{Code: "MO", NameEN: "Macao", NameZH: "中国澳门"},
	{Code: "MX", NameEN: "Mexico", NameZH: "墨西哥"},
	{Code: "MY", NameEN: "Malaysia", NameZH: "马来西亚"},
	{Code: "NL", NameEN: "Netherlands", NameZH: "荷兰"},
	{Code: "NO", NameEN: "Norway", NameZH: "挪威"},
	{Code: "NZ", NameEN: "New Zealand", NameZH: "新西兰"},
	{Code: "PH", NameEN: "Philippines", NameZH: "菲律宾"},
	{Code: "PL", NameEN: "Poland", NameZH: "波兰"},
	{Code: "PT", NameEN: "Portugal", NameZH: "葡萄牙"},
	{Code: "RO", NameEN: "Romania", NameZH: "罗马尼亚"},
	{Code: "RU", NameEN: "Russia", NameZH: "俄罗斯"},
	{Code: "SA", NameEN: "Saudi Arabia", NameZH: "沙特阿拉伯"},
	{Code: "SE", NameEN: "Sweden", NameZH: "瑞典"},
	{Code: "SG", NameEN: "Singapore", NameZH: "新加坡"},
	{Code: "TH", NameEN: "Thailand", NameZH: "泰国"},
	{Code: "TR", NameEN: "Turkey", NameZH: "土耳其"},
	{Code: "TW", NameEN: "Taiwan", NameZH: "中国台湾"},
	{Code: "UA", NameEN: "Ukraine", NameZH: "乌克兰"},
	{Code: "US", NameEN: "United States", NameZH: "美国"},
	{Code: "VN", NameEN: "Vietnam", NameZH: "越南"},
	{Code: "ZA", NameEN: "South Africa", NameZH: "南非"},
}

var knownCountryCodes = func() map[string]bool {
	m := make(map[string]bool, len(countryOptions))
	for _, opt := range countryOptions {
		m[strings.ToUpper(strings.TrimSpace(opt.Code))] = true
	}
	return m
}()

func countryLabel(lang string, opt CountryOption) string {
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(lang)), "en") {
		return opt.Code + " · " + opt.NameEN
	}
	return opt.Code + " · " + opt.NameZH
}

func splitCodes(csv string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, part := range strings.Split(csv, ",") {
		part = strings.ToUpper(strings.TrimSpace(part))
		if part == "" || seen[part] {
			continue
		}
		seen[part] = true
		out = append(out, part)
	}
	return out
}

func hasCode(csv, code string) bool {
	code = strings.ToUpper(strings.TrimSpace(code))
	if code == "" {
		return false
	}
	for _, part := range splitCodes(csv) {
		if part == code {
			return true
		}
	}
	return false
}

func parseCountrySelections(values []string, other string) string {
	seen := map[string]bool{}
	out := []string{}
	add := func(v string) {
		v = strings.ToUpper(strings.TrimSpace(v))
		if v == "" || seen[v] {
			return
		}
		if len(v) < 2 || len(v) > 12 {
			return
		}
		for _, r := range v {
			if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' && r != '_' {
				return
			}
		}
		seen[v] = true
		out = append(out, v)
	}
	for _, v := range values {
		add(v)
	}
	for _, v := range strings.FieldsFunc(other, func(r rune) bool {
		switch r {
		case ',', ';', '\n', '\r', '\t', ' ':
			return true
		default:
			return false
		}
	}) {
		add(v)
	}
	return strings.Join(out, ",")
}

func otherCodes(csv string) string {
	out := []string{}
	for _, code := range splitCodes(csv) {
		if !knownCountryCodes[code] {
			out = append(out, code)
		}
	}
	return strings.Join(out, ", ")
}

func selectedCountryCount(csv string) int {
	return len(splitCodes(csv))
}

func joinSelectedCodes(values []string) string {
	return parseCountrySelections(values, "")
}
