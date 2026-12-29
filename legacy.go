package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"os"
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
	b.WriteString(`<h1>QQWeb 极简版</h1><div class="bar"><a class="btn small gray" href="/legacy/settings">设置</a> <a class="btn small gray" href="/legacy/customfaces">收藏表情</a> <a class="btn small gray" href="/legacy/logout">退出</a></div>`)
	b.WriteString(`<form method="get" action="/legacy"><input name="q" value="` + legacyEscape(q) + `" placeholder="搜索群 / 好友"><button type="submit">搜索</button></form>`)
	pins, muted := legacyReadSets()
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
			b.WriteString(legacyRowHTML("group", id, name, legacyItemSub(it, "group"), pins, muted, q))
		}
	}
	b.WriteString(`</div><h2>好友</h2><div class="card">`)
	if len(friends) == 0 {
		b.WriteString(`<div class="empty">暂无好友</div>`)
	} else {
		for _, it := range friends {
			id := legacyItemID(it, "private")
			name := legacyItemName(it, "private")
			b.WriteString(legacyRowHTML("private", id, name, legacyItemSub(it, "private"), pins, muted, q))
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

func legacyChatHTMLFull(typ, id, name string, msgs []map[string]any, selfID, replyID, replyName string) string {
	var b strings.Builder
	b.WriteString(legacyHeader(name))
	b.WriteString(`<a class="back" href="/legacy">&lt; 会话列表</a>`)
	b.WriteString(`<h1>` + legacyEscape(name) + `</h1>`)
	pins, muted := legacyReadSets()
	key := typ + ":" + id
	b.WriteString(`<div class="bar"><a class="btn small gray" href="` + legacyEscape(legacyChatURL(typ, id, name)) + `">刷新</a>`)
	if typ == "group" {
		b.WriteString(` <a class="btn small gray" href="/legacy/members?type=` + url.QueryEscape(typ) + `&id=` + url.QueryEscape(id) + `&name=` + url.QueryEscape(name) + `">群成员 / 管理</a>`)
	}
	if !pins[key] {
		b.WriteString(` <a class="btn small gray" href="/legacy/sets?action=pin&type=` + url.QueryEscape(typ) + `&id=` + url.QueryEscape(id) + `&name=` + url.QueryEscape(name) + `">置顶</a>`)
	} else {
		b.WriteString(` <a class="btn small gray" href="/legacy/sets?action=unpin&type=` + url.QueryEscape(typ) + `&id=` + url.QueryEscape(id) + `&name=` + url.QueryEscape(name) + `">取消置顶</a>`)
	}
	if !muted[key] {
		b.WriteString(` <a class="btn small gray" href="/legacy/sets?action=mute&type=` + url.QueryEscape(typ) + `&id=` + url.QueryEscape(id) + `&name=` + url.QueryEscape(name) + `">免打扰</a>`)
	} else {
		b.WriteString(` <a class="btn small gray" href="/legacy/sets?action=unmute&type=` + url.QueryEscape(typ) + `&id=` + url.QueryEscape(id) + `&name=` + url.QueryEscape(name) + `">取消免打扰</a>`)
	}
	b.WriteString(`</div>`)
	if len(msgs) == 0 {
		b.WriteString(`<div class="empty">暂无消息</div>`)
	}
	for _, raw := range msgs {
		self := selfID != "" && legacyMapString(raw, "user_id") == selfID
		cls := "msg"
		if self {
			cls += " me"
		}
		mid := legacyMapString(raw, "message_id")
		midNum := fmt.Sprint(raw["message_id"])
		if mid == "" {
			mid = midNum
		}
		replyName := legacyMsgSender(raw)
		b.WriteString(`<div class="` + cls + `"><div class="meta">` + legacyEscape(legacyMsgSender(raw)) + ` · ` + legacyEscape(legacyTime(legacyAnyInt64(raw["time"]))) + `</div><div class="body">` + legacyMessageHTMLFull(raw, msgs) + `</div>`)
		b.WriteString(`<div class="acts">`)
		chatURL := legacyChatURL(typ, id, name)
		b.WriteString(`<a class="btn small gray" href="` + chatURL + `&reply_id=` + url.QueryEscape(mid) + `&reply_name=` + url.QueryEscape(replyName) + `#send">引用</a>`)
		if typ == "group" {
			b.WriteString(` <a class="btn small gray" href="/legacy/action?action=group_poke&type=group&id=` + url.QueryEscape(id) + `&name=` + url.QueryEscape(name) + `&user_id=` + url.QueryEscape(legacyMapString(raw, "user_id")) + `&back=` + url.QueryEscape(chatURL) + `">戳一戳</a>`)
		} else {
			b.WriteString(` <a class="btn small gray" href="/legacy/action?action=friend_poke&type=private&id=` + url.QueryEscape(id) + `&name=` + url.QueryEscape(name) + `&user_id=` + url.QueryEscape(id) + `&back=` + url.QueryEscape(chatURL) + `">戳一戳</a>`)
		}
		if self {
			b.WriteString(` <a class="btn small red" href="/legacy/delete?type=` + url.QueryEscape(typ) + `&id=` + url.QueryEscape(id) + `&name=` + url.QueryEscape(name) + `&message_id=` + url.QueryEscape(mid) + `&back=` + url.QueryEscape(chatURL) + `" onclick="return confirm('撤回这条消息？')">撤回</a>`)
		}
		b.WriteString(`</div></div>`)
	}
	b.WriteString(`<div id="send" class="card">`)
	if replyID != "" {
		b.WriteString(`<div class="bar">引用回复 ` + legacyEscape(replyName) + ` <a class="btn small gray" href="` + legacyChatURL(typ, id, name) + `">取消</a></div>`)
	}
	b.WriteString(`<form method="post" action="/legacy/send"><input type="hidden" name="type" value="` + legacyEscape(typ) + `"><input type="hidden" name="id" value="` + legacyEscape(id) + `"><input type="hidden" name="name" value="` + legacyEscape(name) + `">`)
	if replyID != "" {
		b.WriteString(`<input type="hidden" name="reply_id" value="` + legacyEscape(replyID) + `">`)
	}
	b.WriteString(`<textarea name="text" rows="3" required></textarea><button class="block" type="submit">发送</button></form>`)
	b.WriteString(`<div class="hint"><a href="/legacy/customfaces?type=` + url.QueryEscape(typ) + `&id=` + url.QueryEscape(id) + `&name=` + url.QueryEscape(name) + `">收藏表情</a> · <a href="/legacy/settings">设置</a></div>`)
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
	legacyWriteHTML(w, legacyChatHTMLFull(typ, id, name, msgs, selfID, r.URL.Query().Get("reply_id"), r.URL.Query().Get("reply_name")))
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
	segs := []legacySeg{}
	if rid := strings.TrimSpace(r.FormValue("reply_id")); rid != "" {
		segs = append(segs, legacySeg{Type: "reply", Data: map[string]string{"id": rid}})
	}
	for _, at := range strings.Split(r.FormValue("at_qq"), ",") {
		at = strings.TrimSpace(at)
		if at != "" {
			segs = append(segs, legacySeg{Type: "at", Data: map[string]string{"qq": at}})
		}
	}
	segs = append(segs, legacySeg{Type: "text", Data: map[string]string{"text": text}})
	req := legacySendReq{Message: segs}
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

/* ---------------- legacy 完整功能扩展 ---------------- */

func legacyDataRaw(raw []byte) json.RawMessage {
	var resp struct {
		Data json.RawMessage `json:"data"`
	}
	if legacyDecode(raw, &resp) != nil {
		return nil
	}
	return resp.Data
}
func legacyDataArrayFrom(raw json.RawMessage) []map[string]any {
	var arr []map[string]any
	if legacyDecode(raw, &arr) == nil {
		return arr
	}
	return nil
}
func legacyCallJSON(ctx context.Context, action string, v any) (json.RawMessage, error) {
	b, _ := json.Marshal(v)
	raw, err := legacyCallRaw(ctx, action, b)
	if err != nil {
		return nil, err
	}
	return legacyDataRaw(raw), nil
}
func legacyReadSets() (map[string]bool, map[string]bool) {
	pins, muted := map[string]bool{}, map[string]bool{}
	b, err := os.ReadFile(setsFile())
	if err == nil {
		var j struct {
			Pins  []string `json:"pins"`
			Muted []string `json:"muted"`
		}
		if json.Unmarshal(b, &j) == nil {
			for _, x := range j.Pins {
				pins[x] = true
			}
			for _, x := range j.Muted {
				muted[x] = true
			}
		}
	}
	return pins, muted
}
func legacyWriteSets(pins, muted map[string]bool) {
	p, m := []string{}, []string{}
	for x := range pins {
		p = append(p, x)
	}
	for x := range muted {
		m = append(m, x)
	}
	b, _ := json.Marshal(map[string]any{"pins": p, "muted": m})
	setsMu.Lock()
	defer setsMu.Unlock()
	_ = os.WriteFile(setsFile(), b, 0o600)
}
func legacySafeBack(s, def string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "/legacy") {
		return s
	}
	return def
}

func legacyMessageText(raw map[string]any) string {
	var out []string
	if segs, ok := raw["message"].([]any); ok {
		for _, s := range segs {
			if seg, ok := s.(map[string]any); ok {
				out = append(out, legacySegmentText(seg))
			}
		}
	}
	if len(out) == 0 {
		return legacyMapString(raw, "raw_message")
	}
	return strings.Join(out, "")
}
func legacySegmentText(seg map[string]any) string {
	t := legacyMapString(seg, "type")
	data, _ := seg["data"].(map[string]any)
	switch t {
	case "text":
		return legacyMapString(data, "text")
	case "at":
		n := legacyMapString(data, "name")
		if n == "" {
			n = legacyMapString(data, "qq")
		}
		return "[@" + n + "]"
	case "image":
		return "[图片]"
	case "mface":
		return "[动画表情]"
	case "face":
		return "[表情]"
	case "record":
		return "[语音]"
	case "video":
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
		return legacyMapString(data, "text")
	}
}
func legacyQuoteText(id string, msgs []map[string]any) string {
	for _, m := range msgs {
		if id != "" && fmt.Sprint(m["message_id"]) == id {
			return legacyMsgSender(m) + "：" + legacyMessageText(m)
		}
	}
	if id == "" {
		return "回复"
	}
	return "回复消息 #" + id
}
func legacyMessageHTMLFull(raw map[string]any, msgs []map[string]any) string {
	segs, ok := raw["message"].([]any)
	if !ok {
		segs, _ = raw["message_chain"].([]any)
	}
	if len(segs) == 0 {
		return legacyEscape(legacyMessageText(raw))
	}
	var b strings.Builder
	for _, sAny := range segs {
		seg, ok := sAny.(map[string]any)
		if !ok {
			continue
		}
		t := legacyMapString(seg, "type")
		data, _ := seg["data"].(map[string]any)
		switch t {
		case "reply":
			b.WriteString(`<div class="reply">回复 ` + legacyEscape(legacyQuoteText(legacyMapString(data, "id"), msgs)) + `</div>`)
		case "text":
			b.WriteString(legacyEscape(legacyMapString(data, "text")))
		case "at":
			n := legacyMapString(data, "name")
			if n == "" {
				n = legacyMapString(data, "qq")
			}
			b.WriteString(`<span class="pill">@` + legacyEscape(n) + `</span>`)
		case "image":
			u := legacyMapString(data, "url")
			if u == "" {
				u = legacyMapString(data, "file")
			}
			if strings.HasPrefix(u, "http") {
				b.WriteString(`<img src="/media?u=` + url.QueryEscape(u) + `" alt="图片">`)
			} else {
				b.WriteString("[图片]")
			}
		case "mface":
			u := legacyMapString(data, "url")
			if strings.HasPrefix(u, "http") {
				b.WriteString(`<img src="/media?u=` + url.QueryEscape(u) + `" alt="动画表情">`)
			} else {
				b.WriteString("[动画表情]")
			}
		case "face":
			b.WriteString(`<span class="pill">表情 ` + legacyEscape(legacyMapString(data, "id")) + `</span>`)
		case "record":
			b.WriteString("[语音]")
		case "video":
			u := legacyMapString(data, "url")
			if u == "" {
				u = legacyMapString(data, "file")
			}
			if strings.HasPrefix(u, "http") {
				b.WriteString(`<a href="/media?u=` + url.QueryEscape(u) + `">视频</a>`)
			} else {
				b.WriteString("[视频]")
			}
		case "file":
			b.WriteString("[文件 " + legacyEscape(legacyMapString(data, "name")) + "]")
		case "forward", "node":
			b.WriteString("[聊天记录]")
		case "json", "xml":
			b.WriteString("[卡片消息]")
		default:
			b.WriteString(legacyEscape(legacyMapString(data, "text")))
		}
	}
	return b.String()
}

/* ---------------- legacy 扩展功能 ---------------- */

func legacyMembersHTML(typ, id, name, selfID, myrole, flash string, members []map[string]any) string {
	var b strings.Builder
	b.WriteString(legacyHeader(name + " · 群成员"))
	b.WriteString(`<a class="back" href="` + legacyEscape(legacyChatURL(typ, id, name)) + `">&lt; 返回聊天</a><h1>` + legacyEscape(name) + ` · 群成员</h1>`)
	if flash != "" {
		b.WriteString(`<div class="bar">` + legacyEscape(flash) + `</div>`)
	}
	if len(members) == 0 {
		b.WriteString(`<div class="empty">暂无成员</div>`)
	}
	for _, m := range members {
		uid := legacyMapString(m, "user_id")
		card := legacyMapString(m, "card")
		if card == "" {
			card = legacyMapString(m, "nickname")
		}
		role := legacyMapString(m, "role")
		b.WriteString(`<div class="card"><b>` + legacyEscape(card) + `</b> <span class="meta">QQ ` + legacyEscape(uid) + `</span>`)
		if role == "owner" {
			b.WriteString(` <span class="pill">群主</span>`)
		} else if role == "admin" {
			b.WriteString(` <span class="pill">管理员</span>`)
		}
		b.WriteString(`<br><a class="btn small gray" href="/legacy/action?action=group_poke&type=group&id=` + url.QueryEscape(id) + `&name=` + url.QueryEscape(name) + `&user_id=` + url.QueryEscape(uid) + `">戳一戳</a> `)
		if uid != selfID && (myrole == "owner" || myrole == "admin") {
			b.WriteString(`<a class="btn small gray" href="/legacy/action?action=set_group_ban&duration=600&type=group&id=` + url.QueryEscape(id) + `&name=` + url.QueryEscape(name) + `&user_id=` + url.QueryEscape(uid) + `">禁言10分</a> <a class="btn small gray" href="/legacy/action?action=set_group_ban&duration=0&type=group&id=` + url.QueryEscape(id) + `&name=` + url.QueryEscape(name) + `&user_id=` + url.QueryEscape(uid) + `">解除禁言</a> `)
			if myrole == "owner" {
				b.WriteString(`<a class="btn small gray" href="/legacy/action?action=set_group_admin&enable=true&type=group&id=` + url.QueryEscape(id) + `&name=` + url.QueryEscape(name) + `&user_id=` + url.QueryEscape(uid) + `">设为管理员</a> <a class="btn small gray" href="/legacy/action?action=set_group_admin&enable=false&type=group&id=` + url.QueryEscape(id) + `&name=` + url.QueryEscape(name) + `&user_id=` + url.QueryEscape(uid) + `">取消管理员</a> <a class="btn small red" href="/legacy/action?action=set_group_kick&type=group&id=` + url.QueryEscape(id) + `&name=` + url.QueryEscape(name) + `&user_id=` + url.QueryEscape(uid) + `">移出本群</a> `)
			}
		}
		b.WriteString(`</div>`)
	}
	b.WriteString(legacyFooter())
	return b.String()
}
func legacyMembers(w http.ResponseWriter, r *http.Request) {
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
	var gid uint64
	gid, _ = strconv.ParseUint(id, 10, 64)
	raw, err := legacyCallJSON(ctx, "get_group_member_list", map[string]any{"group_id": gid})
	if err != nil {
		legacyErrPage(w, r, "成员加载失败", err.Error(), legacyChatURL(typ, id, name))
		return
	}
	members := legacyDataArrayFrom(raw)
	selfID := legacySelfID(ctx)
	myrole := ""
	for _, m := range members {
		if legacyMapString(m, "user_id") == selfID {
			myrole = legacyMapString(m, "role")
			break
		}
	}
	legacyWriteHTML(w, legacyMembersHTML(typ, id, name, selfID, myrole, "", members))
}
func legacyAction(w http.ResponseWriter, r *http.Request) {
	if !legacyRequireAuth(w, r) {
		return
	}
	typ, id, name, err := legacyConvParams(r)
	if err != nil {
		legacyErrPage(w, r, "参数错误", err.Error(), "/legacy")
		return
	}
	action := strings.TrimSpace(r.FormValue("action"))
	uid := strings.TrimSpace(r.FormValue("user_id"))
	back := legacySafeBack(r.FormValue("back"), legacyChatURL(typ, id, name))
	var n uint64
	n, _ = strconv.ParseUint(id, 10, 64)
	var payload map[string]any
	switch action {
	case "group_poke":
		payload = map[string]any{"group_id": n, "user_id": uid}
	case "friend_poke":
		payload = map[string]any{"user_id": n, "target_id": n}
	case "set_group_ban":
		dur, _ := strconv.ParseInt(r.FormValue("duration"), 10, 64)
		payload = map[string]any{"group_id": n, "user_id": uid, "duration": dur}
	case "set_group_admin":
		payload = map[string]any{"group_id": n, "user_id": uid, "enable": strings.TrimSpace(r.FormValue("enable")) == "true"}
	case "set_group_kick":
		payload = map[string]any{"group_id": n, "user_id": uid}
	case "set_group_card":
		payload = map[string]any{"group_id": n, "user_id": uid, "card": r.FormValue("card")}
	default:
		legacyErrPage(w, r, "操作失败", "不支持的动作", back)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	if _, err := legacyCallJSON(ctx, action, payload); err != nil {
		legacyErrPage(w, r, "操作失败", err.Error(), back)
		return
	}
	http.Redirect(w, r, back, http.StatusSeeOther)
}
func legacyDelete(w http.ResponseWriter, r *http.Request) {
	if !legacyRequireAuth(w, r) {
		return
	}
	typ, id, name, err := legacyConvParams(r)
	if err != nil {
		legacyErrPage(w, r, "参数错误", err.Error(), "/legacy")
		return
	}
	mid := strings.TrimSpace(r.URL.Query().Get("message_id"))
	back := legacyChatURL(typ, id, name)
	if mid == "" {
		legacyErrPage(w, r, "撤回失败", "缺少 message_id", back)
		return
	}
	var payload any = map[string]any{"message_id": mid}
	if n, e := strconv.ParseInt(mid, 10, 64); e == nil {
		payload = map[string]any{"message_id": n}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	if _, err := legacyCallJSON(ctx, "delete_msg", payload); err != nil {
		legacyErrPage(w, r, "撤回失败", err.Error(), back)
		return
	}
	http.Redirect(w, r, back, http.StatusSeeOther)
}
func legacySets(w http.ResponseWriter, r *http.Request) {
	if !legacyRequireAuth(w, r) {
		return
	}
	typ, id, name, err := legacyConvParams(r)
	if err != nil {
		legacyErrPage(w, r, "参数错误", err.Error(), "/legacy")
		return
	}
	key := typ + ":" + id
	pins, muted := legacyReadSets()
	act := r.URL.Query().Get("action")
	switch act {
	case "pin":
		pins[key] = true
	case "unpin":
		delete(pins, key)
	case "mute":
		muted[key] = true
	case "unmute":
		delete(muted, key)
	}
	legacyWriteSets(pins, muted)
	http.Redirect(w, r, legacyChatURL(typ, id, name), http.StatusSeeOther)
}
func legacyCustomFaces(w http.ResponseWriter, r *http.Request) {
	if !legacyRequireAuth(w, r) {
		return
	}
	typ, id, name, _ := legacyConvParams(r)
	back := "/legacy"
	if typ != "" {
		back = legacyChatURL(typ, id, name)
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	raw, err := legacyCallJSON(ctx, "fetch_custom_face_detail", map[string]any{"count": 500})
	if err != nil {
		legacyErrPage(w, r, "表情加载失败", err.Error(), back)
		return
	}
	faces := legacyDataArrayFrom(raw)
	var b strings.Builder
	b.WriteString(legacyHeader("收藏表情"))
	b.WriteString(`<a class="back" href="` + legacyEscape(back) + `">&lt; 返回</a><h1>收藏表情（` + strconv.Itoa(len(faces)) + `）</h1>`)
	if len(faces) == 0 {
		b.WriteString(`<div class="empty">没有收藏表情</div>`)
	}
	b.WriteString(`<div class="grid">`)
	for _, f := range faces {
		u := legacyMapString(f, "url")
		if u == "" {
			continue
		}
		desc := legacyMapString(f, "desc")
		eid := legacyMapString(f, "emoji_id")
		b.WriteString(`<div class="card" style="width:150px;text-align:center"><img src="/media?u=` + url.QueryEscape(u) + `" style="max-width:120px;max-height:120px"><br><span class="meta">` + legacyEscape(desc) + `</span><br>`)
		if typ != "" {
			b.WriteString(`<a class="btn small" href="/legacy/sendface?type=` + url.QueryEscape(typ) + `&id=` + url.QueryEscape(id) + `&name=` + url.QueryEscape(name) + `&url=` + url.QueryEscape(u) + `">发送</a> `)
		}
		b.WriteString(`<a class="btn small gray" href="/legacy/faceaction?action=move_custom_face_to_front&emoji_id=` + url.QueryEscape(eid) + `&back=` + url.QueryEscape(r.URL.RequestURI()) + `">置前</a> <a class="btn small red" href="/legacy/faceaction?action=delete_custom_face&emoji_id=` + url.QueryEscape(eid) + `&back=` + url.QueryEscape(r.URL.RequestURI()) + `">删除</a></div>`)
	}
	b.WriteString(`</div>` + legacyFooter())
	legacyWriteHTML(w, b.String())
}
func legacySendFace(w http.ResponseWriter, r *http.Request) {
	if !legacyRequireAuth(w, r) {
		return
	}
	typ, id, name, err := legacyConvParams(r)
	if err != nil {
		legacyErrPage(w, r, "参数错误", err.Error(), "/legacy")
		return
	}
	u := strings.TrimSpace(r.URL.Query().Get("url"))
	back := legacyChatURL(typ, id, name)
	if u == "" {
		legacyErrPage(w, r, "发送失败", "缺少表情地址", back)
		return
	}
	var n uint64
	n, _ = strconv.ParseUint(id, 10, 64)
	req := map[string]any{"message": []map[string]any{{"type": "image", "data": map[string]any{"file": u, "summary": "[动画表情]"}}}}
	action := "send_private_msg"
	if typ == "group" {
		req["group_id"] = n
		action = "send_group_msg"
	} else {
		req["user_id"] = n
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	if _, err := legacyCallJSON(ctx, action, req); err != nil {
		legacyErrPage(w, r, "发送失败", err.Error(), back)
		return
	}
	http.Redirect(w, r, back, http.StatusSeeOther)
}
func legacyFaceAction(w http.ResponseWriter, r *http.Request) {
	if !legacyRequireAuth(w, r) {
		return
	}
	action := strings.TrimSpace(r.URL.Query().Get("action"))
	if action != "delete_custom_face" && action != "move_custom_face_to_front" {
		legacyErrPage(w, r, "操作失败", "不支持的动作", "/legacy")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	if _, err := legacyCallJSON(ctx, action, map[string]any{"emoji_id": strings.TrimSpace(r.URL.Query().Get("emoji_id"))}); err != nil {
		legacyErrPage(w, r, "操作失败", err.Error(), "/legacy")
		return
	}
	back := legacySafeBack(r.URL.Query().Get("back"), "/legacy")
	http.Redirect(w, r, back, http.StatusSeeOther)
}
func legacySettingsHTML(pairCode string, ttl int, selfID, selfName, msg string) string {
	var b strings.Builder
	b.WriteString(legacyHeader("设置"))
	b.WriteString(`<a class="back" href="/legacy">&lt; 会话列表</a><h1>设置</h1>`)
	if msg != "" {
		b.WriteString(`<div class="bar">` + legacyEscape(msg) + `</div>`)
	}
	if selfID != "" {
		b.WriteString(`<div class="bar">当前账号：` + legacyEscape(selfName) + ` <span class="meta">QQ ` + legacyEscape(selfID) + `</span></div>`)
	}
	b.WriteString(`<div class="card"><h3>配对码</h3><div class="meta">`)
	if pairCode != "" {
		b.WriteString(legacyEscape(pairCode) + `（剩余 ` + strconv.Itoa(ttl) + ` 秒）`)
	} else {
		b.WriteString(`已过期`)
	}
	b.WriteString(`</div></div>`)
	b.WriteString(`<div class="card"><h3>访问令牌</h3><form method="post" action="/legacy/settings"><input type="hidden" name="op" value="token"><input type="password" name="current" placeholder="当前访问令牌"><input type="password" name="next" placeholder="新令牌（至少 12 位）"><button class="block" type="submit">修改访问令牌</button></form></div>`)
	b.WriteString(`<div class="card"><a class="btn gray" href="/legacy/settings?op=rotate">生成新配对码</a> <a class="btn red" href="/legacy/settings?op=logoutall">退出其他设备</a></div>`)
	b.WriteString(`<div class="card"><div class="meta">极简版使用纯 HTML 表单和服务端跳转，兼容旧浏览器内核。</div></div>` + legacyFooter())
	return b.String()
}
func legacySettings(w http.ResponseWriter, r *http.Request) {
	if !legacyRequireAuth(w, r) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	selfID := legacySelfID(ctx)
	selfName := ""
	if me, err := backend.Probe(ctx); err == nil {
		selfName = legacyMapString(me, "nickname")
	}
	msg := ""
	if r.Method == http.MethodPost {
		_ = r.ParseForm()
		if r.FormValue("op") == "token" {
			cur := strings.TrimSpace(r.FormValue("current"))
			next := strings.TrimSpace(r.FormValue("next"))
			if !verifyAccessToken(cur) {
				msg = "当前访问令牌不正确"
			} else if len(next) < 12 || len(next) > 128 {
				msg = "新令牌长度需为 12-128 位"
			} else {
				salt := randHex(16)
				sum, err := pbkdf2Key(next, salt)
				if err != nil {
					msg = "令牌修改失败"
				} else {
					cfg.TokenSalt = salt
					cfg.TokenHash = sum
					saveConfig()
					audit("token_change", "", clientIP(r), "")
					msg = "令牌已修改"
				}
			}
		}
	}
	if op := r.URL.Query().Get("op"); op != "" {
		if op == "rotate" {
			rotatePairCode(defaultPairTTL)
			audit("paircode_rotate", "", clientIP(r), "")
			http.Redirect(w, r, "/legacy/settings", http.StatusSeeOther)
			return
		}
		if op == "logoutall" {
			_, d := identity(r)
			except := ""
			if d != nil {
				except = d.ID
			}
			logoutAll(except)
			audit("logout_all", "", clientIP(r), except)
			http.Redirect(w, r, "/legacy/settings", http.StatusSeeOther)
			return
		}
	}
	code, ttl := currentPairCode()
	legacyWriteHTML(w, legacySettingsHTML(code, ttl, selfID, selfName, msg))
}
func legacyLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(cookieName); err == nil {
		revokeSession(hashSID(c.Value))
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/", HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode, MaxAge: -1})
	http.Redirect(w, r, "/legacy/pair", http.StatusSeeOther)
}
func legacyRowHTML(typ, id, name, sub string, pins, muted map[string]bool, q string) string {
	key := typ + ":" + id
	cls := "row"
	if pins[key] {
		cls += " pinned"
	}
	if muted[key] {
		cls += " muted"
	}
	var b strings.Builder
	b.WriteString(`<div class="` + cls + `"><a href="` + legacyEscape(legacyChatURL(typ, id, name)) + `"><span class="name">` + legacyEscape(name) + `</span><br><span class="sub">` + legacyEscape(sub))
	if pins[key] {
		b.WriteString(` <span class="pill">置顶</span>`)
	}
	if muted[key] {
		b.WriteString(` <span class="pill">免打扰</span>`)
	}
	b.WriteString(`</span></a>`)
	b.WriteString(`<br><a class="btn small gray" href="/legacy/sets?action=`)
	if pins[key] {
		b.WriteString("unpin")
	} else {
		b.WriteString("pin")
	}
	b.WriteString(`&type=` + url.QueryEscape(typ) + `&id=` + url.QueryEscape(id) + `&name=` + url.QueryEscape(name))
	if q != "" {
		b.WriteString(`&q=` + url.QueryEscape(q))
	}
	b.WriteString(`">`)
	if pins[key] {
		b.WriteString("取消置顶")
	} else {
		b.WriteString("置顶")
	}
	b.WriteString(`</a>`)
	b.WriteString(`</div>`)
	return b.String()
}
