package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const legacyCSS = `body{margin:0 auto;max-width:640px;padding:12px;background:#141517;color:#e8e8ea;font:14px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI","Microsoft YaHei",sans-serif}
*{box-sizing:border-box}
a{color:#0a84ff;text-decoration:none}
h1{font-size:18px;margin:0 0 12px}
h2{font-size:15px;margin:18px 0 8px;color:#8b8d93}
.card{background:#1e1f22;border:1px solid #2c2d31;padding:12px;margin:0 0 12px}
.row{display:block;padding:10px;border-bottom:1px solid #2c2d31;color:#e8e8ea}
.row:last-child{border-bottom:none}
.row .name{font-size:15px}
.row .sub{font-size:12px;color:#8b8d93}
.msg{padding:8px 0;border-bottom:1px solid #2c2d31;overflow-wrap:break-word;word-wrap:break-word}
.msg.me{text-align:right}
.msg .meta{font-size:11px;color:#8b8d93;margin-bottom:3px}
.msg .body{white-space:pre-wrap}
.msg img{max-width:100%;height:auto}
form{margin:12px 0 0}
textarea,input{width:100%;padding:10px;font-size:16px;color:#e8e8ea;background:#16171a;border:1px solid #2c2d31;border-radius:6px;margin-bottom:8px}
button{width:100%;padding:12px;font-size:16px;background:#0a84ff;color:#fff;border:none;border-radius:6px}
.back{display:inline-block;margin-bottom:10px;color:#0a84ff;font-size:13px}
.err{color:#ff5f57;margin:8px 0}
.empty{color:#8b8d93;text-align:center;padding:20px 0}
.hint{color:#8b8d93;font-size:12.5px;margin-top:10px}`

func legacyEscape(s string) string { return html.EscapeString(s) }

func legacyAnyString(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case float64:
		if x == float64(int64(x)) {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 0x66, -1, 64)
	case json.Number:
		return x.String()
	case bool:
		if x {
			return "true"
		}
		return "false"
	default:
		b, _ := json.Marshal(x)
		return string(b)
	}
}

func legacyAnyInt64(v any) int64 {
	switch x := v.(type) {
	case float64:
		return int64(x)
	case int:
		return int64(x)
	case int64:
		return x
	case json.Number:
		n, _ := x.Int64()
		return n
	case string:
		n, _ := strconv.ParseInt(strings.TrimSpace(x), 10, 64)
		return n
	default:
		return 0
	}
}

func legacyMapString(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	return legacyAnyString(m[key])
}

func legacyDataArray(raw []byte) []map[string]any {
	var resp struct {
		Data json.RawMessage `json:"data"`
	}
	if legacyDecode(raw, &resp) != nil {
		return nil
	}
	var arr []map[string]any
	if legacyDecode(resp.Data, &arr) == nil {
		return arr
	}
	return nil
}

func legacyDecode(raw []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	return dec.Decode(v)
}

func legacyCallRaw(ctx context.Context, action string, payload []byte) ([]byte, error) {
	st, out, err := backend.Call(ctx, action, payload)
	if err != nil {
		return nil, err
	}
	if st != http.StatusOK {
		return nil, fmt.Errorf("协议端返回 %d", st)
	}
	var resp struct {
		Status  string `json:"status"`
		Retcode int    `json:"retcode"`
		Message string `json:"message"`
	}
	if legacyDecode(out, &resp) != nil {
		return nil, fmt.Errorf("协议端响应格式异常")
	}
	if resp.Status != "" && resp.Status != "ok" {
		if resp.Message != "" {
			return nil, fmt.Errorf("%s", resp.Message)
		}
		return nil, fmt.Errorf("协议端返回失败")
	}
	return out, nil
}

func legacyLists(ctx context.Context) ([]map[string]any, []map[string]any, error) {
	lctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	var groups, friends []map[string]any
	var gRaw, fRaw []byte
	var gErr, fErr error
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		gRaw, gErr = legacyCallRaw(lctx, "get_group_list", []byte("{}"))
	}()
	go func() {
		defer wg.Done()
		fRaw, fErr = legacyCallRaw(lctx, "get_friend_list", []byte("{}"))
	}()
	wg.Wait()
	if gErr != nil {
		return nil, nil, gErr
	}
	if fErr != nil {
		return nil, nil, fErr
	}
	groups = legacyDataArray(gRaw)
	friends = legacyDataArray(fRaw)
	return groups, friends, nil
}

func legacyMessages(ctx context.Context, typ, id string) ([]map[string]any, error) {
	payload := ""
	action := ""
	if typ == "group" {
		action = "get_group_msg_history"
		payload = `{"group_id":` + id + `,"count":30}`
	} else {
		action = "get_friend_msg_history"
		payload = `{"user_id":` + id + `,"count":30}`
	}
	raw, err := legacyCallRaw(ctx, action, []byte(payload))
	if err != nil {
		return nil, err
	}
	msgs := legacyDataArray(raw)
	if len(msgs) == 0 {
		var resp struct {
			Data struct {
				Messages []map[string]any `json:"messages"`
			} `json:"data"`
		}
		if legacyDecode(raw, &resp) == nil {
			msgs = resp.Data.Messages
		}
	}
	sort.Slice(msgs, func(i, j int) bool { return legacyAnyInt64(msgs[i]["time"]) < legacyAnyInt64(msgs[j]["time"]) })
	return msgs, nil
}

func legacyHeader(title string) string {
	return `<!DOCTYPE html><html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><meta http-equiv="X-UA-Compatible" content="IE=edge"><title>` + legacyEscape(title) + `</title><style>` + legacyCSS + `</style></head><body><div class="wrap">`
}

func legacyFooter() string { return `</div></body></html>` }

func legacyWriteHTML(w http.ResponseWriter, s string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(s))
}

func legacyErrPage(w http.ResponseWriter, r *http.Request, title, msg, back string) {
	var b strings.Builder
	b.WriteString(legacyHeader(title))
	b.WriteString(`<a class="back" href="` + legacyEscape(back) + `">&lt; 返回</a>`)
	b.WriteString(`<div class="card"><div class="err">` + legacyEscape(msg) + `</div></div>`)
	b.WriteString(legacyFooter())
	legacyWriteHTML(w, b.String())
}

func legacyRequireAuth(w http.ResponseWriter, r *http.Request) bool {
	if _, d := identity(r); d != nil {
		return true
	}
	http.Redirect(w, r, "/legacy/pair", http.StatusFound)
	return false
}

func legacyPairHTML(errMsg string) string {
	var b strings.Builder
	b.WriteString(legacyHeader("QQWeb 极简版登录"))
	b.WriteString(`<h1>QQWeb 极简版</h1><div class="card"><form method="post" action="/legacy/pair">`)
	b.WriteString(`<label>配对码</label><input name="code" inputmode="numeric" maxlength="6" autocomplete="off">`)
	b.WriteString(`<label>访问令牌</label><input name="token" type="password" autocomplete="off">`)
	b.WriteString(`<label>设备名称</label><input name="name" placeholder="老设备">`)
	if errMsg != "" {
		b.WriteString(`<div class="err">` + legacyEscape(errMsg) + `</div>`)
	}
	b.WriteString(`<button type="submit">登录</button></form></div><div class="hint">极简版适用于老浏览器：只保留会话列表、最近消息和文本发送。</div>`)
	b.WriteString(`<div class="hint">现代设备可返回 <a href="/">完整版</a>。</div>`)
	b.WriteString(legacyFooter())
	return b.String()
}

func legacyPair(w http.ResponseWriter, r *http.Request) {
	if _, d := identity(r); d != nil {
		http.Redirect(w, r, "/legacy", http.StatusFound)
		return
	}
	switch r.Method {
	case http.MethodGet:
		legacyWriteHTML(w, legacyPairHTML(""))
	case http.MethodPost:
		ip := clientIP(r)
		if !allow("legacy_pair:"+ip, 5, 0.02) {
			http.Error(w, "尝试过于频繁，请稍后再试", http.StatusTooManyRequests)
			return
		}
		if err := r.ParseForm(); err != nil {
			http.Error(w, "bad form", http.StatusBadRequest)
			return
		}
		code := strings.TrimSpace(r.FormValue("code"))
		token := strings.TrimSpace(r.FormValue("token"))
		name := strings.TrimSpace(r.FormValue("name"))
		if name == "" {
			name = "老设备"
		}
		if code == "" && token == "" {
			legacyWriteHTML(w, legacyPairHTML("配对码和访问令牌任填一个"))
			return
		}
		req, err := createPairReq(code, token, name, r.UserAgent(), ip, "", "")
		if err != nil {
			noteFailure(ip)
			audit("legacy_pair_fail", err.Error(), ip, "")
			legacyWriteHTML(w, legacyPairHTML(err.Error()))
			return
		}
		if req.Status != "approved" || req.SID == "" {
			legacyWriteHTML(w, legacyPairHTML("授权未完成，请稍后再试"))
			return
		}
		resetFailure(ip)
		audit("legacy_pair_ok", req.Name, ip, req.DeviceID)
		setSessionCookie(w, req.SID)
		http.Redirect(w, r, "/legacy", http.StatusSeeOther)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func legacyItemID(item map[string]any, typ string) string {
	if typ == "group" {
		return legacyMapString(item, "group_id")
	}
	return legacyMapString(item, "user_id")
}

func legacyItemName(item map[string]any, typ string) string {
	if typ == "group" {
		return legacyMapString(item, "group_name")
	}
	if s := legacyMapString(item, "remark"); s != "" {
		return s
	}
	return legacyMapString(item, "nickname")
}

func legacyItemSub(item map[string]any, typ string) string {
	if typ == "group" {
		n := legacyAnyInt64(item["member_count"])
		if n > 0 {
			return strconv.FormatInt(n, 10) + " 人"
		}
		return "群聊"
	}
	return "QQ " + legacyItemID(item, typ)
}

func legacyChatURL(typ, id, name string) string {
	return "/legacy/chat?type=" + url.QueryEscape(typ) + "&id=" + url.QueryEscape(id) + "&name=" + url.QueryEscape(name)
}

func legacyListHTML(groups, friends []map[string]any, q string) string {
	var b strings.Builder
	b.WriteString(legacyHeader("QQWeb 极简版"))
	b.WriteString(`<h1>QQWeb 极简版</h1>`)
	b.WriteString(`<form method="get" action="/legacy"><input name="q" value="` + legacyEscape(q) + `" placeholder="搜索群 / 好友"><button type="submit">搜索</button></form>`)
	needle := strings.ToLower(strings.TrimSpace(q))
	filter := func(items []map[string]any, typ string) []map[string]any {
		out := []map[string]any{}
		for _, it := range items {
			name := strings.ToLower(legacyItemName(it, typ))
			id := strings.ToLower(legacyItemID(it, typ))
			if needle == "" || strings.Contains(name, needle) || strings.Contains(id, needle) {
				out = append(out, it)
			}
		}
		return out
	}
	groups = filter(groups, "group")
	friends = filter(friends, "private")
	if len(groups) == 0 && len(friends) == 0 {
		b.WriteString(`<div class="empty">没有会话</div>`)
	}
	b.WriteString(`<h2>群聊</h2><div class="card">`)
	if len(groups) == 0 {
		b.WriteString(`<div class="empty">暂无群聊</div>`)
	} else {
		for _, it := range groups {
			id := legacyItemID(it, "group")
			name := legacyItemName(it, "group")
			b.WriteString(`<a class="row" href="` + legacyEscape(legacyChatURL("group", id, name)) + `"><span class="name">` + legacyEscape(name) + `</span><br><span class="sub">` + legacyEscape(legacyItemSub(it, "group")) + `</span></a>`)
		}
	}
	b.WriteString(`</div><h2>好友</h2><div class="card">`)
	if len(friends) == 0 {
		b.WriteString(`<div class="empty">暂无好友</div>`)
	} else {
		for _, it := range friends {
			id := legacyItemID(it, "private")
			name := legacyItemName(it, "private")
			b.WriteString(`<a class="row" href="` + legacyEscape(legacyChatURL("private", id, name)) + `"><span class="name">` + legacyEscape(name) + `</span><br><span class="sub">` + legacyEscape(legacyItemSub(it, "private")) + `</span></a>`)
		}
	}
	b.WriteString(`</div>` + legacyFooter())
	return b.String()
}

func legacyHome(w http.ResponseWriter, r *http.Request) {
	if !legacyRequireAuth(w, r) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	groups, friends, err := legacyLists(ctx)
	if err != nil {
		legacyErrPage(w, r, "加载失败", err.Error(), "/legacy/pair")
		return
	}
	legacyWriteHTML(w, legacyListHTML(groups, friends, r.URL.Query().Get("q")))
}

func legacyConvParams(r *http.Request) (string, string, string, error) {
	get := func(k string) string {
		if v := strings.TrimSpace(r.URL.Query().Get(k)); v != "" {
			return v
		}
		return strings.TrimSpace(r.FormValue(k))
	}
	typ := strings.ToLower(get("type"))
	id := get("id")
	name := get("name")
	if typ != "group" && typ != "private" {
		return "", "", "", fmt.Errorf("会话类型不正确")
	}
	if _, err := strconv.ParseUint(id, 10, 64); err != nil {
		return "", "", "", fmt.Errorf("会话 ID 不正确")
	}
	if name == "" {
		if typ == "group" {
			name = "群 " + id
		} else {
			name = "好友 " + id
		}
	}
	return typ, id, name, nil
}

func legacyTime(ts int64) string {
	if ts <= 0 {
		return ""
	}
	return time.Unix(ts, 0).Format("01-02 15:04")
}

func legacyMsgSender(raw map[string]any) string {
	if sender, ok := raw["sender"].(map[string]any); ok {
		if s := legacyMapString(sender, "card"); s != "" {
			return s
		}
		if s := legacyMapString(sender, "nickname"); s != "" {
			return s
		}
	}
	if s := legacyMapString(raw, "sender_id"); s != "" {
		return s
	}
	return legacyMapString(raw, "user_id")
}

func legacySelfID(ctx context.Context) string {
	me, err := backend.Probe(ctx)
	if err != nil {
		return ""
	}
	return legacyMapString(me, "user_id")
}

func legacyMessageHTML(raw map[string]any) string {
	var segs []any
	if v, ok := raw["message"].([]any); ok {
		segs = v
	} else if v, ok := raw["message_chain"].([]any); ok {
		segs = v
	}
	if len(segs) > 0 {
		var out strings.Builder
		for _, sAny := range segs {
			seg, _ := sAny.(map[string]any)
			out.WriteString(legacySegmentHTML(seg))
		}
		if out.Len() > 0 {
			return out.String()
		}
	}
	if s := legacyMapString(raw, "raw_message"); s != "" {
		return legacyEscape(s)
	}
	return "[消息]"
}

func legacySegmentHTML(seg map[string]any) string {
	if seg == nil {
		return ""
	}
	t := legacyMapString(seg, "type")
	data, _ := seg["data"].(map[string]any)
	switch t {
	case "text":
		return legacyEscape(legacyMapString(data, "text"))
	case "at":
		name := legacyMapString(data, "name")
		if name == "" {
			name = legacyMapString(data, "qq")
		}
		return "[@" + legacyEscape(name) + "]"
	case "image":
		u := legacyMapString(data, "url")
		if u == "" {
			u = legacyMapString(data, "file")
		}
		if strings.HasPrefix(u, "http") {
			return `<img src="/media?u=` + url.QueryEscape(u) + `" alt="图片">`
		}
		return "[图片]"
	case "mface":
		return "[动画表情]"
	case "face":
		return "[表情]"
	case "record":
		return "[语音]"
	case "video":
		u := legacyMapString(data, "url")
		if u == "" {
			u = legacyMapString(data, "file")
		}
		if strings.HasPrefix(u, "http") {
			return `<a href="/media?u=` + url.QueryEscape(u) + `">视频</a>`
		}
		return "[视频]"
	case "file":
		return "[文件]"
	case "reply":
		return "[回复]"
	case "forward", "node":
		return "[聊天记录]"
	case "json", "xml":
		return "[卡片消息]"
	default:
		if s := legacyMapString(data, "text"); s != "" {
			return legacyEscape(s)
		}
		return ""
	}
}

func legacyChatHTML(typ, id, name string, msgs []map[string]any, selfID string) string {
	var b strings.Builder
	b.WriteString(legacyHeader(name))
	b.WriteString(`<a class="back" href="/legacy">&lt; 会话列表</a>`)
	b.WriteString(`<h1>` + legacyEscape(name) + `</h1>`)
	if len(msgs) == 0 {
		b.WriteString(`<div class="empty">暂无消息</div>`)
	}
	for _, raw := range msgs {
		self := selfID != "" && legacyMapString(raw, "user_id") == selfID
		cls := "msg"
		if self {
			cls += " me"
		}
		b.WriteString(`<div class="` + cls + `"><div class="meta">` + legacyEscape(legacyMsgSender(raw)) + ` · ` + legacyEscape(legacyTime(legacyAnyInt64(raw["time"]))) + `</div><div class="body">` + legacyMessageHTML(raw) + `</div></div>`)
	}
	b.WriteString(`<form method="post" action="/legacy/send"><input type="hidden" name="type" value="` + legacyEscape(typ) + `"><input type="hidden" name="id" value="` + legacyEscape(id) + `"><input type="hidden" name="name" value="` + legacyEscape(name) + `"><textarea name="text" rows="3" required></textarea><button type="submit">发送</button></form>`)
	b.WriteString(legacyFooter())
	return b.String()
}

func legacyChat(w http.ResponseWriter, r *http.Request) {
	if !legacyRequireAuth(w, r) {
		return
	}
	typ, id, name, err := legacyConvParams(r)
	if err != nil {
		legacyErrPage(w, r, "参数错误", err.Error(), "/legacy")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	selfID := legacySelfID(ctx)
	msgs, err := legacyMessages(ctx, typ, id)
	if err != nil {
		legacyErrPage(w, r, "消息加载失败", err.Error(), "/legacy")
		return
	}
	legacyWriteHTML(w, legacyChatHTML(typ, id, name, msgs, selfID))
}

func legacySend(w http.ResponseWriter, r *http.Request) {
	if !legacyRequireAuth(w, r) {
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	ip := clientIP(r)
	if !allow("legacy_send:"+ip, 10, 0.5) {
		http.Error(w, "发送过于频繁，请稍后再试", http.StatusTooManyRequests)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	r2 := *r
	r2.URL = r.URL
	typ, id, name, err := legacyConvParams(&r2)
	if err != nil {
		legacyErrPage(w, r, "参数错误", err.Error(), "/legacy")
		return
	}
	text := strings.TrimSpace(r.FormValue("text"))
	if text == "" {
		http.Redirect(w, r, legacyChatURL(typ, id, name), http.StatusSeeOther)
		return
	}
	if len([]rune(text)) > 2000 {
		legacyErrPage(w, r, "发送失败", "文本过长", legacyChatURL(typ, id, name))
		return
	}
	n, _ := strconv.ParseUint(id, 10, 64)
	type legacySeg struct {
		Type string            `json:"type"`
		Data map[string]string `json:"data"`
	}
	type legacySendReq struct {
		GroupID uint64      `json:"group_id,omitempty"`
		UserID  uint64      `json:"user_id,omitempty"`
		Message []legacySeg `json:"message"`
	}
	req := legacySendReq{Message: []legacySeg{{Type: "text", Data: map[string]string{"text": text}}}}
	action := "send_private_msg"
	if typ == "group" {
		req.GroupID = n
		action = "send_group_msg"
	} else {
		req.UserID = n
	}
	body, _ := json.Marshal(req)
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	if _, err := legacyCallRaw(ctx, action, body); err != nil {
		legacyErrPage(w, r, "发送失败", err.Error(), legacyChatURL(typ, id, name))
		return
	}
	http.Redirect(w, r, legacyChatURL(typ, id, name), http.StatusSeeOther)
}
