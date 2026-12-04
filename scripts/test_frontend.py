"""Exercise the built React app against the actual Go API and real starter records."""
from playwright.sync_api import sync_playwright, expect

with sync_playwright() as p:
    browser = p.chromium.launch()
    page = browser.new_page(viewport={"width": 1366, "height": 900})
    errors = []
    page.on("pageerror", lambda error: errors.append(str(error)))
    page.on("console", lambda message: print("browser:", message.type, message.text) if message.type == "error" else None)
    page.on("response", lambda response: print("HTTP", response.status, response.url) if response.status >= 400 else None)
    page.goto("http://127.0.0.1:8080")
    page.screenshot(path="frontend-initial.png", full_page=True)
    expect(page.get_by_role("heading", name="Find the issue that matters.")).to_be_visible()
    page.get_by_role("button", name="Find good first issues in Kubernetes", exact=True).click()
    expect(page.get_by_text("2 results returned")).to_be_visible()
    expect(page.get_by_role("link", name="retry.OnErrorWithContext / retry.RetryOnConflictWithContext", exact=False)).to_be_visible()
    page.screenshot(path="frontend-search.png", full_page=True)
    # Stub only the external API response for deterministic browser interaction tests.
    page.route("**/api/live-search?*", lambda route: route.fulfill(json={"source":"github_live","query":{"repo":"kubernetes/kubernetes"},"total_count":1,"incomplete_results":False,"elapsed_ms":10,"hits":[{"repo":"kubernetes/kubernetes","number":1,"title":"Live test result","url":"https://github.com/kubernetes/kubernetes/issues/1","kind":"issue","state":"open","score":0}]}))
    page.get_by_role("button", name="GitHub live", exact=True).click()
    expect(page.get_by_text("GitHub Live results", exact=True)).to_be_visible()
    expect(page.get_by_role("link",name="Live test result",exact=False)).to_be_visible()
    assert page.locator(".score").inner_text()=="GitHub Live"
    page.get_by_role("button",name="IndexForge index",exact=True).click()
    expect(page.get_by_text("2 results returned")).to_be_visible()
    assert page.locator(".score").first.inner_text().startswith("BM25")
    page.get_by_role("button", name="Repositories", exact=True).click()
    expect(page.get_by_role("heading", name="Repository index")).to_be_visible()
    page.get_by_label("Repository URL or owner/name").fill("https://github.com/prometheus/prometheus")
    expect(page.get_by_text("go run ./cmd/indexforge import -repos prometheus/prometheus -pages 10 -data data/index.json", exact=True)).to_be_visible()
    page.get_by_role("button", name="Cluster", exact=True).click()
    expect(page.get_by_role("heading", name="Query execution")).to_be_visible()
    expect(page.get_by_text("Logical shards only; no independent-node measurements in local mode.")).to_be_visible()
    page.get_by_role("button", name="Evidence", exact=True).click()
    expect(page.get_by_role("heading", name="Engineering evidence")).to_be_visible()
    page.get_by_label("Color theme").select_option("dark")
    page.screenshot(path="frontend-evidence-dark.png", full_page=True)
    page.get_by_role("navigation",name="Workspaces").get_by_role("button", name="Search", exact=True).click()
    page.set_viewport_size({"width":390,"height":844})
    page.screenshot(path="frontend-mobile.png", full_page=True)
    assert page.evaluate("document.documentElement.scrollWidth <= window.innerWidth"), "mobile overflow"
    assert not errors, errors
    browser.close()
