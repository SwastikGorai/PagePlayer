package api

import (
	"testing"
)

func (e *env) admin(method, path, body string) (int, map[string]any) {
	e.t.Helper()
	return e.call(method, path, "admin-token", body)
}

func (e *env) plan(slug string) map[string]any {
	e.t.Helper()
	_, body := e.admin("GET", "/admin/plans", "")
	for _, p := range body["list"].([]any) {
		if p.(map[string]any)["slug"] == slug {
			return p.(map[string]any)
		}
	}
	e.t.Fatalf("no plan %q in %v", slug, body)
	return nil
}

func TestPlansAdminAndPublic(t *testing.T) {
	e := setup(t)

	status, body := e.call("GET", "/v1/plans", "", "")
	if plans := body["plans"].([]any); status != 200 || body["signup_mode"] != "open" || len(plans) != 1 || plans[0].(map[string]any)["slug"] != "free" {
		t.Fatalf("public plans = %d %v", status, body)
	}
	if status, _ := e.call("GET", "/admin/plans", "", ""); status != 401 {
		t.Fatalf("plans without the admin token = %d", status)
	}

	status, pro := e.admin("POST", "/admin/plans", `{"slug":"pro","name":"Pro","max_sites":3,"engines":["kokoro","chatterbox"],"is_public":false,"is_default":true}`)
	if status != 201 || pro["is_default"] != true {
		t.Fatalf("create plan = %d %v", status, pro)
	}
	if e.plan("free")["is_default"] != false {
		t.Fatal("two default plans")
	}
	if status, body := e.admin("PATCH", "/admin/plans/"+pro["id"].(string), `{"is_default":false}`); status != 400 {
		t.Fatalf("removing the only default = %d %v", status, body)
	}
	if status, body := e.admin("POST", "/admin/plans", `{"slug":"pro","name":"Again"}`); status != 409 {
		t.Fatalf("duplicate slug = %d %v", status, body)
	}
	if status, body := e.admin("PATCH", "/admin/plans/"+pro["id"].(string), `{"chars_per_month":-1}`); status != 400 {
		t.Fatalf("negative limit = %d %v", status, body)
	}
	if _, body := e.call("GET", "/v1/plans", "", ""); len(body["plans"].([]any)) != 1 {
		t.Fatalf("a non-public plan is listed: %v", body)
	}

	a := e.signup("a@example.com")
	status, me := e.as(a, "GET", "/v1/me", "")
	if status != 200 || me["plan_slug"] != "pro" || me["site_count"] != 0.0 || me["chars_this_month"] != 0.0 || me["stored_bytes"] != 0.0 || me["plan"].(map[string]any)["max_sites"] != 3.0 {
		t.Fatalf("me = %d %v", status, me)
	}
	status, engines := e.as(a, "GET", "/v1/me/engines", "")
	if list := engines["list"].([]any); status != 200 || len(list) != 2 || list[0].(map[string]any)["engine"] != "kokoro" || list[0].(map[string]any)["ready"] != false {
		t.Fatalf("engines = %d %v", status, engines)
	}
}

func TestPlanLimitsSitesEnginesAndNewPosts(t *testing.T) {
	e := setup(t)
	a := e.signup("a@example.com")
	if status, body := e.admin("PATCH", "/admin/plans/"+e.plan("free")["id"].(string), `{"max_new_posts_per_day":1}`); status != 200 {
		t.Fatalf("patch plan = %d %v", status, body)
	}

	if status, body := e.as(a, "POST", "/v1/me/sites", `{"slug":"a-blog","name":"A","domains":["a.test"],"engine":"chatterbox"}`); status != 400 {
		t.Fatalf("engine outside the plan = %d %v", status, body)
	}
	status, site := e.as(a, "POST", "/v1/me/sites", `{"slug":"a-blog","name":"A","domains":["a.test"]}`)
	if status != 201 || site["engine"] != "kokoro" {
		t.Fatalf("create = %d %v", status, site)
	}
	e.verifyAll(site["id"].(string))
	if status, body := e.as(a, "POST", "/v1/me/sites", `{"slug":"a-two","name":"A2","domains":["a2.test"]}`); status != 409 {
		t.Fatalf("second site on a one-site plan = %d %v", status, body)
	}
	if _, me := e.as(a, "GET", "/v1/me", ""); me["site_count"] != 1.0 {
		t.Fatalf("me = %v", me)
	}

	resolve := func(url string) (int, map[string]any) {
		return e.call("POST", "/v1/resolve", "", `{"site_key":"`+site["site_key"].(string)+`","url":"`+url+`"}`)
	}
	if status, body := resolve("https://a.test/one"); status != 200 || body["status"] != "preparing" {
		t.Fatalf("first post = %d %v", status, body)
	}
	if status, body := resolve("https://a.test/two"); status != 200 || body["status"] != "quota_exceeded" {
		t.Fatalf("second new post on a one-post plan = %d %v", status, body)
	}
}

func TestAccountApprovalAndSuspension(t *testing.T) {
	e := setup(t)
	e.s.Cfg.SignupMode = "approval"
	a := e.signup("a@example.com")

	status, pending := e.admin("GET", "/admin/accounts?status=pending", "")
	if list := pending["list"].([]any); status != 200 || len(list) != 1 || list[0].(map[string]any)["email"] != "a@example.com" || list[0].(map[string]any)["password_hash"] != nil {
		t.Fatalf("pending accounts = %d %v", status, pending)
	}
	id := pending["list"].([]any)[0].(map[string]any)["id"].(string)
	setStatus := func(s string) {
		t.Helper()
		if status, body := e.admin("PATCH", "/admin/accounts/"+id, `{"status":"`+s+`"}`); status != 200 || body["status"] != s {
			t.Fatalf("set %s = %d %v", s, status, body)
		}
	}

	if status, body := e.admin("PATCH", "/admin/accounts/"+id, `{"status":"banned"}`); status != 400 {
		t.Fatalf("unknown status = %d %v", status, body)
	}
	if status, body := e.admin("PATCH", "/admin/accounts/"+id, `{"plan_id":"`+e.site.ID+`"}`); status != 400 {
		t.Fatalf("unknown plan = %d %v", status, body)
	}

	setStatus("active")
	status, site := e.as(a, "POST", "/v1/me/sites", `{"slug":"a-blog","name":"A","domains":["a.test"]}`)
	if status != 201 {
		t.Fatalf("create after approval = %d %v", status, site)
	}
	e.verifyAll(site["id"].(string))
	resolve := func() int {
		status, _ := e.call("POST", "/v1/resolve", "", `{"site_key":"`+site["site_key"].(string)+`","url":"https://a.test/post"}`)
		return status
	}
	feed := func() int {
		resp := e.request("GET", "/feed/a-blog.xml", "", "")
		resp.Body.Close()
		return resp.StatusCode
	}
	if resolve() != 200 || feed() != 200 {
		t.Fatalf("active account: resolve %d, feed %d", resolve(), feed())
	}
	setStatus("suspended")
	if resolve() != 403 || feed() != 404 {
		t.Fatalf("suspended account: resolve %d, feed %d", resolve(), feed())
	}
	if status, me := e.as(a, "GET", "/v1/me", ""); status != 200 || me["status"] != "suspended" {
		t.Fatalf("a suspended account cannot see its status: %d %v", status, me)
	}
	setStatus("active")
	if resolve() != 200 {
		t.Fatalf("reactivated account: resolve %d", resolve())
	}
	if status, _ := e.resolve("https://blog.test/post"); status != 200 {
		t.Fatalf("operator site resolve = %d", status)
	}
}
