package web

import (
	"mypicture/internal/models"
	"strings"
)

var messages = map[string]map[string]string{
	"site_name":            {"en": "Site name", "zh-CN": "站点名称"},
	"upload":               {"en": "Upload", "zh-CN": "上传"},
	"continue_upload":      {"en": "Continue uploading", "zh-CN": "继续上传"},
	"language":             {"en": "Language", "zh-CN": "语言"},
	"lang_zh":              {"en": "简体中文", "zh-CN": "简体中文"},
	"lang_en":              {"en": "English", "zh-CN": "English"},
	"skip_to_content":      {"en": "Skip to content", "zh-CN": "跳到正文"},
	"footer_default":       {"en": "Minimal image hosting service.", "zh-CN": "极简图片托管服务。"},
	"tgbots_api_base_url":  {"en": "TGBots API base URL", "zh-CN": "TGBots API 基础地址"},
	"admin":                {"en": "Admin", "zh-CN": "后台"},
	"logout":               {"en": "Sign out", "zh-CN": "退出"},
	"dashboard":            {"en": "Dashboard", "zh-CN": "仪表盘"},
	"site_settings":        {"en": "Site settings", "zh-CN": "站点设置"},
	"captcha":              {"en": "Human verification", "zh-CN": "人机验证"},
	"telegram_channel":     {"en": "Telegram channel", "zh-CN": "Telegram 通道"},
	"image_management":     {"en": "Images", "zh-CN": "图片管理"},
	"account_security":     {"en": "Account security", "zh-CN": "账号安全"},
	"upload_images":        {"en": "Upload images", "zh-CN": "上传图片"},
	"home_upload_desc":     {"en": "Upload multiple images and get direct links and Markdown snippets for the current batch.", "zh-CN": "支持多图上传，上传后展示本次结果，便于复制直链与 Markdown 引用。"},
	"drag_or_click":        {"en": "Drag images here, or choose files below.", "zh-CN": "拖拽图片到这里，或点击下方按钮选择。"},
	"image_only":           {"en": "Images only. You can add or remove files before uploading.", "zh-CN": "仅允许图片文件，上传前可继续增减文件。"},
	"choose_images":        {"en": "Choose images", "zh-CN": "选择图片"},
	"clear_list":           {"en": "Clear list", "zh-CN": "清空列表"},
	"no_files":             {"en": "No files selected.", "zh-CN": "尚未选择文件。"},
	"start_upload":         {"en": "Start upload", "zh-CN": "开始上传"},
	"verify_then_continue": {"en": "Complete verification to continue uploading", "zh-CN": "完成验证后继续上传"},
	"admin_login":          {"en": "Admin sign in", "zh-CN": "管理员登录"},
	"username":             {"en": "Username", "zh-CN": "用户名"},
	"password":             {"en": "Password", "zh-CN": "密码"},
	"sign_in":              {"en": "Sign in", "zh-CN": "登录"},
	"invalid_submission":   {"en": "Invalid submission.", "zh-CN": "提交无效。"},
	"not_found":            {"en": "Not found", "zh-CN": "未找到"},
	"not_found_desc":       {"en": "The requested page or image does not exist.", "zh-CN": "请求的页面或图片不存在。"},
	"back_home":            {"en": "Back to home", "zh-CN": "返回首页"},
	"upload_result":        {"en": "Upload results", "zh-CN": "上传结果"},
	"open_original":        {"en": "Open original", "zh-CN": "打开原图"},
	"copy_link":            {"en": "Copy", "zh-CN": "复制"},
	"link":                 {"en": "Link", "zh-CN": "链接"},
	"markdown_embed":       {"en": "Markdown", "zh-CN": "Markdown 引用"},
	"copied":               {"en": "Copied", "zh-CN": "已复制"},
	"setup":                {"en": "Initialize site", "zh-CN": "初始化站点"},
	"bootstrap_token":      {"en": "Bootstrap token", "zh-CN": "Bootstrap Token"},
	"site_description":     {"en": "Site description", "zh-CN": "站点描述"},
	"complete_setup":       {"en": "Complete setup", "zh-CN": "完成初始化"},
	"setup_done":           {"en": "Initialization complete", "zh-CN": "初始化完成"},

	"admin_username":        {"en": "Administrator username", "zh-CN": "管理员用户名"},
	"admin_password":        {"en": "Administrator password", "zh-CN": "管理员密码"},
	"confirm_password":      {"en": "Confirm password", "zh-CN": "确认密码"},
	"setup_created_account": {"en": "Administrator account created", "zh-CN": "管理员账号已创建"},
	"setup_done_desc":       {"en": "Initialization is complete. Use the administrator account you just created to sign in.", "zh-CN": "初始化已完成，请使用刚刚创建的管理员账号登录。"},
	"go_admin_login":        {"en": "Go to admin sign in", "zh-CN": "前往后台登录"},
	"generated_username":    {"en": "Administrator username", "zh-CN": "管理员用户名"},
	"generated_password":    {"en": "Administrator password", "zh-CN": "管理员密码"},
	"visit_confirmation":    {"en": "View confirmation", "zh-CN": "访问确认"},
	"continue_viewing":      {"en": "I understand, continue", "zh-CN": "我已知晓并继续访问"},
	"cancel":                {"en": "Cancel", "zh-CN": "取消"},
	"resource_id":           {"en": "Resource ID", "zh-CN": "资源 ID"},
	"filename":              {"en": "Filename", "zh-CN": "文件名"},
	"blocked_451":           {"en": "Unavailable for legal reasons", "zh-CN": "因法律原因不可用"},
	"blocked_451_desc":      {"en": "Access to this image is restricted in your region by the image policy.", "zh-CN": "该图片已按图片属性在当前地区受限。"},
	"current_password":      {"en": "Current password", "zh-CN": "当前密码"},
	"new_password":          {"en": "New password", "zh-CN": "新密码"},
	"confirm_new_password":  {"en": "Confirm new password", "zh-CN": "确认新密码"},
	"update_password":       {"en": "Update password", "zh-CN": "更新密码"},
	"enable_upload_captcha": {"en": "Enable verification before upload", "zh-CN": "启用上传前验证"},
	"verification_provider": {"en": "Provider", "zh-CN": "验证类型"},
	"save_captcha":          {"en": "Save verification settings", "zh-CN": "保存验证配置"},
	"gateway_base_url":      {"en": "TGBots API base URL", "zh-CN": "TGBots API 基础地址"},

	"search_regions":                 {"en": "Search regions", "zh-CN": "搜索地区"},
	"select_all":                     {"en": "Select all", "zh-CN": "全选"},
	"clear_selected":                 {"en": "Clear selected", "zh-CN": "清空已选"},
	"done":                           {"en": "Done", "zh-CN": "完成"},
	"region_none_selected":           {"en": "No region selected", "zh-CN": "未选择地区"},
	"region_selected_suffix":         {"en": "selected", "zh-CN": "已选"},
	"region_other_codes":             {"en": "Other region codes", "zh-CN": "其他地区代码"},
	"region_other_codes_placeholder": {"en": "Example: XK, ZZ", "zh-CN": "例如：XK, ZZ"},
	"bot_token":                      {"en": "Bot token", "zh-CN": "Bot Token"},
	"chat_id":                        {"en": "Chat ID", "zh-CN": "Chat ID"},
	"save_telegram":                  {"en": "Save Telegram settings", "zh-CN": "保存 Telegram 配置"},
	"channel_test":                   {"en": "Channel test", "zh-CN": "通道测试"},
	"channel_test_desc":              {"en": "Use the saved channel settings to verify gateway connectivity.", "zh-CN": "使用已保存的通道配置验证网关连通性。"},
	"test_channel":                   {"en": "Test channel", "zh-CN": "测试通道"},
	"image_total":                    {"en": "Images", "zh-CN": "图片总数"},
	"current_admin":                  {"en": "Current admin", "zh-CN": "当前管理员"},
	"recent_images":                  {"en": "Recent images", "zh-CN": "最近图片"},
	"recent_audit_logs":              {"en": "Recent audit logs", "zh-CN": "最近审计日志"},
	"manage":                         {"en": "Manage", "zh-CN": "进入管理"},

	"page_label":                     {"en": "Page", "zh-CN": "页码"},
	"previous_page":                  {"en": "Previous", "zh-CN": "上一页"},
	"next_page":                      {"en": "Next", "zh-CN": "下一页"},
	"preview":                        {"en": "Preview", "zh-CN": "预览"},
	"file":                           {"en": "File", "zh-CN": "文件"},
	"status":                         {"en": "Status", "zh-CN": "状态"},
	"time":                           {"en": "Time", "zh-CN": "时间"},
	"action":                         {"en": "Action", "zh-CN": "动作"},
	"target":                         {"en": "Target", "zh-CN": "目标"},
	"detail":                         {"en": "Detail", "zh-CN": "详情"},
	"normal":                         {"en": "Normal", "zh-CN": "正常"},
	"deleted":                        {"en": "Deleted", "zh-CN": "已删除"},
	"no_images":                      {"en": "No images yet.", "zh-CN": "暂无图片。"},
	"search_images":                  {"en": "Search by filename, ID or hash", "zh-CN": "按文件名、ID、哈希搜索"},
	"include_deleted":                {"en": "Include deleted", "zh-CN": "包含已删除"},
	"filter":                         {"en": "Filter", "zh-CN": "筛选"},
	"policy":                         {"en": "Policy", "zh-CN": "策略"},
	"created_at":                     {"en": "Created", "zh-CN": "创建时间"},
	"edit":                           {"en": "Edit", "zh-CN": "编辑"},
	"no_matching_images":             {"en": "No matching images.", "zh-CN": "没有匹配的图片。"},
	"edit_image":                     {"en": "Edit image", "zh-CN": "编辑图片"},
	"view_original":                  {"en": "View original", "zh-CN": "查看原图"},
	"access_mode":                    {"en": "Access mode", "zh-CN": "访问模式"},
	"public":                         {"en": "Public", "zh-CN": "公开"},
	"restricted":                     {"en": "Restricted", "zh-CN": "受限"},
	"hotlink_policy":                 {"en": "Hotlink policy", "zh-CN": "站外引用"},
	"allow":                          {"en": "Allow", "zh-CN": "允许"},
	"deny":                           {"en": "Deny", "zh-CN": "禁止"},
	"geo_policy":                     {"en": "Region policy", "zh-CN": "地区策略"},
	"geo_none":                       {"en": "No region restriction", "zh-CN": "不限制地区"},
	"geo_block_selected":             {"en": "Block selected regions (451)", "zh-CN": "封禁所选地区（451）"},
	"geo_allow_selected":             {"en": "Allow selected regions only (451 otherwise)", "zh-CN": "仅允许所选地区（其他地区 451）"},
	"geo_regions":                    {"en": "Regions", "zh-CN": "地区列表"},
	"generic_confirmation":           {"en": "Require manual confirmation before viewing", "zh-CN": "访问前需手动确认"},
	"sensitive_mode":                 {"en": "Sensitive image handling", "zh-CN": "敏感图片处理"},
	"sensitive_normal":               {"en": "No sensitive prompt", "zh-CN": "不启用敏感提示"},
	"sensitive_warn":                 {"en": "Warn and require confirmation", "zh-CN": "提示并要求确认"},
	"sensitive_reason":               {"en": "Sensitive reason", "zh-CN": "敏感原因"},
	"sensitive_reason_adult":         {"en": "Adult / sexual", "zh-CN": "成人 / 情色"},
	"sensitive_reason_graphic":       {"en": "Graphic / violent", "zh-CN": "暴力 / 血腥"},
	"sensitive_reason_spoiler":       {"en": "Spoiler / surprise", "zh-CN": "剧透 / 惊喜内容"},
	"sensitive_reason_custom":        {"en": "Custom", "zh-CN": "自定义"},
	"sensitive_note":                 {"en": "Custom notice", "zh-CN": "自定义提示"},
	"sensitive_note_placeholder":     {"en": "Shown on the confirmation page and placeholder image.", "zh-CN": "显示在确认页和占位图中的说明。"},
	"save_image_policy":              {"en": "Save image attributes", "zh-CN": "保存图片属性"},
	"hard_delete":                    {"en": "Hard delete", "zh-CN": "硬删除"},
	"hard_delete_desc":               {"en": "Hard deletion invalidates records, clears cache, and returns a friendly 404 for future visits.", "zh-CN": "硬删除后记录失效、缓存清理、后续访问返回友好 404。"},
	"delete_reason":                  {"en": "Delete reason", "zh-CN": "删除原因"},
	"confirm_hard_delete":            {"en": "This action cannot be undone. Continue?", "zh-CN": "该操作不可撤销，确认继续？"},
	"confirm_delete":                 {"en": "Confirm hard delete", "zh-CN": "确认硬删除"},
	"default_geo_policy":             {"en": "Default region policy", "zh-CN": "默认地区策略"},
	"default_geo_regions":            {"en": "Default regions", "zh-CN": "默认地区列表"},
	"default_confirm":                {"en": "Default manual confirmation", "zh-CN": "默认访问前确认"},
	"upload_limit_mb":                {"en": "Upload size limit (MB)", "zh-CN": "上传大小上限（MB）"},
	"upload_rate_limit":              {"en": "Upload rate limit per minute", "zh-CN": "每分钟上传频率限制"},
	"allowed_mimes":                  {"en": "Allowed MIME list", "zh-CN": "允许的 MIME 列表"},

	"select_allowed_mimes":          {"en": "Select allowed MIME types", "zh-CN": "选择允许的 MIME 类型"},
	"mime_none_selected":            {"en": "No MIME type selected", "zh-CN": "未选择 MIME 类型"},
	"mime_other_values":             {"en": "Other MIME values", "zh-CN": "其他 MIME 值"},
	"mime_other_values_placeholder": {"en": "Example: image/heic, video/quicktime", "zh-CN": "例如：image/heic, video/quicktime"},
	"save_site":                     {"en": "Save site settings", "zh-CN": "保存站点设置"},
	"seo_title":                     {"en": "SEO title", "zh-CN": "SEO 标题"},
	"seo_keywords":                  {"en": "SEO keywords", "zh-CN": "SEO 关键词"},
	"seo_description":               {"en": "SEO description", "zh-CN": "SEO 描述"},
	"footer_html":                   {"en": "Footer HTML", "zh-CN": "页脚 HTML"},
	"region_restricted_placeholder": {"en": "Region restricted (451)", "zh-CN": "地区限制（451）"},
	"sensitive_placeholder":         {"en": "Sensitive image. Open the page and confirm to continue.", "zh-CN": "敏感图片，打开页面并确认后继续查看。"},
	"confirm_placeholder":           {"en": "Open the image page and confirm viewing first.", "zh-CN": "请先打开图片页面并确认访问。"},
	"consent_desc_default":          {"en": "This image requires a confirmation before the original file is served.", "zh-CN": "该图片要求在访问原始资源前进行确认。"},
	"consent_desc_sensitive":        {"en": "This image is marked as sensitive and requires confirmation before viewing.", "zh-CN": "该图片被标记为敏感内容，访问前需要确认。"},
	"theme_light_dark":              {"en": "Light mode is used by default and switches automatically when the browser prefers dark mode.", "zh-CN": "默认浅色，并在浏览器偏好深色时自动切换。"},
	"backend_entry_hidden":          {"en": "", "zh-CN": ""},
	"save_success":                  {"en": "Saved successfully.", "zh-CN": "保存成功。"},
	"image_policy_saved":            {"en": "Image attributes saved.", "zh-CN": "图片属性已保存。"},
	"site_saved":                    {"en": "Site settings saved.", "zh-CN": "站点设置已保存。"},
	"captcha_saved":                 {"en": "Verification settings saved.", "zh-CN": "人机验证配置已保存。"},
	"telegram_saved":                {"en": "Telegram settings saved.", "zh-CN": "Telegram 通道配置已保存。"},
	"test_success":                  {"en": "Test succeeded.", "zh-CN": "测试成功。"},

	"preview_unavailable_placeholder": {"en": "Preview temporarily unavailable", "zh-CN": "预览暂不可用"},
	"file_unavailable_desc":           {"en": "The original file is temporarily unavailable. Please try again later.", "zh-CN": "原图暂时不可用，请稍后重试。"},
	"friendly_404":                    {"en": "Friendly 404", "zh-CN": "友好 404"},
}

func normalizeLang(lang string) string {
	lang = strings.ToLower(strings.TrimSpace(lang))
	if lang == "" {
		return "en"
	}
	for _, part := range strings.Split(lang, ",") {
		part = strings.TrimSpace(part)
		if idx := strings.Index(part, ";"); idx >= 0 {
			part = strings.TrimSpace(part[:idx])
		}
		if strings.HasPrefix(part, "zh") {
			return "zh-CN"
		}
		if strings.HasPrefix(part, "en") {
			return "en"
		}
	}
	if strings.Contains(lang, "zh") {
		return "zh-CN"
	}
	return "en"
}

func t(lang, key string) string {
	lang = normalizeLang(lang)
	if m, ok := messages[key]; ok {
		if s, ok := m[lang]; ok && s != "" {
			return s
		}
		if s, ok := m["zh-CN"]; ok && s != "" {
			return s
		}
	}
	return key
}

func consentMessage(lang string, img models.Image) string {
	if img.SensitiveMode == "warn" {
		msg := t(lang, "consent_desc_sensitive")
		if note := strings.TrimSpace(img.SensitiveNote); note != "" {
			return msg + " " + note
		}
		return msg
	}
	return t(lang, "consent_desc_default")
}

func sensitiveReasonLabel(lang, reason string) string {
	switch strings.TrimSpace(reason) {
	case "adult":
		return t(lang, "sensitive_reason_adult")
	case "graphic":
		return t(lang, "sensitive_reason_graphic")
	case "spoiler":
		return t(lang, "sensitive_reason_spoiler")
	case "custom":
		return t(lang, "sensitive_reason_custom")
	default:
		return "-"
	}
}

func geoPolicyLabel(lang, mode string) string {
	switch strings.TrimSpace(mode) {
	case "block_selected":
		return t(lang, "geo_block_selected")
	case "allow_selected":
		return t(lang, "geo_allow_selected")
	default:
		return t(lang, "geo_none")
	}
}

func geoSummary(lang string, img models.Image) string {
	label := geoPolicyLabel(lang, img.GeoPolicyMode)
	if strings.TrimSpace(img.GeoCountries) == "" || img.GeoPolicyMode == "none" {
		return label
	}
	return label + " · " + img.GeoCountries
}

func sensitiveSummary(lang string, img models.Image) string {
	if img.SensitiveMode != "warn" {
		return t(lang, "sensitive_normal")
	}
	return t(lang, "sensitive_warn") + " · " + sensitiveReasonLabel(lang, img.SensitiveReason)
}
