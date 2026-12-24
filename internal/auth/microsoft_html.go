package auth

import (
	"fmt"
	"html"
	"strings"
)

// 回调页面的文案（按浏览器语言二选一）。
const (
	pageTitleSuccessZH = "授权已完成"
	pageTitleFailureZH = "授权失败"
	pageHintSuccessZH  = "授权已完成，请关闭此页面并返回启动器。"
	pageHintFailureZH  = "授权未完成，请返回启动器重新登录。"

	pageTitleSuccessEN = "Authorization complete"
	pageTitleFailureEN = "Authorization failed"
	pageHintSuccessEN  = "Authorization complete. You can close this page and return to the launcher."
	pageHintFailureEN  = "Authorization was not completed. Return to the launcher and sign in again."
)

// 回调页面的骨架：深色简洁风格，不含外部资源。
const microsoftAuthPageTemplate = `<!DOCTYPE html>
<html lang="%s">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>%s</title>
<style>
  :root { color-scheme: dark; }
  * { box-sizing: border-box; }
  body {
    margin: 0; min-height: 100vh; display: flex; align-items: center; justify-content: center;
    background: radial-gradient(circle at 50%% 0%%, #26262e 0%%, #14141a 65%%);
    color: #f2f2f5; font-family: "Segoe UI", "Microsoft YaHei", system-ui, sans-serif;
  }
  .card {
    width: min(420px, calc(100vw - 48px)); padding: 40px 32px; border-radius: 18px;
    background: rgba(30, 30, 38, 0.92); border: 1px solid rgba(255, 255, 255, 0.08);
    box-shadow: 0 24px 60px rgba(0, 0, 0, 0.45); text-align: center;
  }
  .badge {
    width: 64px; height: 64px; margin: 0 auto 24px; border-radius: 50%%; display: flex;
    align-items: center; justify-content: center; font-size: 30px; line-height: 1;
  }
  .badge.ok { background: rgba(75, 209, 138, 0.16); color: #4bd18a; }
  .badge.fail { background: rgba(255, 107, 107, 0.16); color: #ff6b6b; }
  h1 { margin: 0 0 12px; font-size: 20px; font-weight: 600; letter-spacing: 0.02em; }
  p { margin: 0; font-size: 14px; line-height: 1.7; color: #b9b9c6; }
  p.detail { margin-top: 14px; font-size: 12px; color: #8f8f9e; word-break: break-word; }
</style>
</head>
<body>
  <main class="card">
    <div class="badge %s">%s</div>
    <h1>%s</h1>
    <p>%s</p>%s
  </main>
</body>
</html>
`

// preferredLang 从 Accept-Language 判断回调页面用中文还是英文。
func preferredLang(acceptLanguage string) string {
	if strings.Contains(strings.ToLower(acceptLanguage), "zh") {
		return "zh"
	}
	return "en"
}

// microsoftAuthPage 生成浏览器回调页面；detail 是失败时的原因说明（可为空）。
func microsoftAuthPage(lang string, success bool, detail string) string {
	title, hint := pageTitleFailureEN, pageHintFailureEN
	langTag, badgeClass, badge := "en", "fail", "&#10005;"
	if lang == "zh" {
		title, hint = pageTitleFailureZH, pageHintFailureZH
		langTag = "zh-CN"
	}
	if success {
		badgeClass, badge = "ok", "&#10003;"
		if lang == "zh" {
			title, hint = pageTitleSuccessZH, pageHintSuccessZH
		} else {
			title, hint = pageTitleSuccessEN, pageHintSuccessEN
		}
	}

	detailLine := ""
	if strings.TrimSpace(detail) != "" {
		detailLine = fmt.Sprintf("\n    <p class=\"detail\">%s</p>", html.EscapeString(detail))
	}
	return fmt.Sprintf(microsoftAuthPageTemplate, langTag, html.EscapeString(title),
		badgeClass, badge, html.EscapeString(title), html.EscapeString(hint), detailLine)
}
