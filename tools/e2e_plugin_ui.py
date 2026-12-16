"""插件系统前端端到端回归。

用法：
    python3 tools/e2e_plugin_ui.py <宿主地址> <插件包 .nap 路径>

前置：宿主已启动、已安装 playwright（pip install playwright && playwright install chromium）。
退出码：0 全部通过，1 有失败项，2 参数错误。

入口说明：插件中心是右侧伪浏览器的固定首个页签，内容跑在隔离 iframe 内，
因此卡片列表与卡片操作都要经 `#browser-frame` 的 frame locator 访问。
"""

import os
import sys
import time

from playwright.sync_api import sync_playwright

results = []


def check(name, ok, extra=""):
    results.append((name, ok, extra))
    print(("PASS " if ok else "FAIL ") + name + ((" | " + extra) if extra else ""))


CENTER_TAB = "#browser-tabs .tab[data-id='note-ai.plugin-center:market']"


def open_center(page, center):
    """切回插件中心页签。

    授予权限或新装 panel 视图后，宿主会自动打开并激活该插件页签，
    iframe 随之换成插件视图；断言中心页内容前必须先点回固定首 tab。
    """
    page.click(CENTER_TAB)
    page.wait_for_timeout(800)
    center.locator("header h2").wait_for(timeout=5000)


def main():
    base = sys.argv[1] if len(sys.argv) > 1 else "http://127.0.0.1:8125"
    pkg = sys.argv[2] if len(sys.argv) > 2 else ""

    if not pkg:
        print("缺少插件包路径。用法: python3 tools/e2e_plugin_ui.py <宿主地址> <.nap 路径>")
        return 2
    if not os.path.isfile(pkg):
        print("插件包不存在: " + pkg)
        return 2

    with sync_playwright() as p:
        browser = p.chromium.launch()
        page = browser.new_page(viewport={"width": 1440, "height": 900})
        errors = []
        page.on("pageerror", lambda e: errors.append(str(e)))
        page.on(
            "console",
            lambda m: errors.append(m.text)
            if m.type == "error" and "Failed to load resource" not in m.text
            else None,
        )

        page.goto(base, wait_until="networkidle")
        # 用带时间戳的用户名注册，避免复用账号时 /api/auth/register 返回 400 污染错误断言。
        username = "ui_e2e_" + str(int(time.time()))
        page.evaluate(
            """async (username) => {
                await fetch('/api/auth/register', {
                  method: 'POST', headers: {'Content-Type': 'application/json'},
                  body: JSON.stringify({username, password: 'secret123'})
                });
            }""",
            username,
        )
        page.reload(wait_until="networkidle")

        # 清理上一轮中断遗留的演示插件，保证脚本可重复执行（宿主数据目录会持久化）。
        page.evaluate(
            """async () => {
                const res = await fetch('/api/plugins');
                const data = await res.json().catch(() => ({plugins: []}));
                for (const item of data.plugins || []) {
                  if (item.id.includes('e2e-demo')) {
                    await fetch('/api/plugins/' + encodeURIComponent(item.id), {method: 'DELETE'});
                  }
                }
            }"""
        )
        page.reload(wait_until="networkidle")

        center = page.frame_locator("#browser-frame")

        page.wait_for_selector("#plugin-browser:not([hidden])", timeout=5000)
        check("右侧伪浏览器常驻显示", page.is_visible("#plugin-browser"))

        panel_width = page.evaluate(
            """() => Math.round(document.getElementById('plugin-browser')
                                 .getBoundingClientRect().width)"""
        )
        check("右侧面板首次打开为最小宽度 360px", abs(panel_width - 360) <= 2, str(panel_width))

        check(
            "模型配置按钮不在对话区头部",
            page.locator(".panel-header #llm-config-btn").count() == 0,
        )
        check(
            "模型配置按钮不在页面任意位置（已迁入菜单与插件中心）",
            page.locator("#llm-config-btn").count() == 0,
        )
        check(
            "账号菜单内含模型配置项",
            page.locator("#account-menu [data-account-action='llm-config']").count() == 1,
        )

        tabs = page.evaluate(
            """() => Array.from(document.querySelectorAll('#browser-tabs .tab'))
                         .map(t => ({ id: t.dataset.id, text: t.textContent.trim(),
                                      pinned: !!t.querySelector('.pin'),
                                      close: !!t.querySelector('.close') }))"""
        )
        first = tabs[0] if tabs else {}
        check(
            "插件中心固定为第一个页签",
            first.get("id") == "note-ai.plugin-center:market" and first.get("pinned") is True,
            str(tabs),
        )
        check(
            "固定页签没有关闭按钮",
            first.get("pinned") is True and first.get("close") is False,
            str(first),
        )
        address = page.inner_text("#browser-address")
        check("地址栏指向插件中心", "plugin://note-ai.plugin-center/market" in address, address)

        center.locator(".empty").wait_for(timeout=5000)
        check(
            "插件中心空状态可见",
            center.locator(".empty").is_visible(),
            center.locator(".empty").inner_text().replace("\n", " ")[:40],
        )

        check(
            "插件中心提供模型配置入口",
            center.locator("[data-center-llm-config]").count() == 1,
        )
        center.locator("[data-center-llm-config]").click()
        page.wait_for_timeout(900)
        check(
            "插件中心模型配置入口可打开弹窗",
            page.evaluate("() => !document.getElementById('llm-config-modal').hidden"),
        )
        page.evaluate("() => closeLLMConfigModal()")

        page.set_input_files("#plugin-file-input", pkg)
        page.wait_for_selector("#plugin-modal:not([hidden])", timeout=20000)
        title = page.inner_text("#plugin-modal-title")
        check("安装后弹出权限确认", "授权确认" in title, title)
        checks = page.query_selector_all("#plugin-modal-body [data-permission]")
        check("权限项数量正确", len(checks) == 2, f"{len(checks)} 项")
        check(
            "权限默认全部不勾选",
            all(not c.is_checked() for c in checks),
            str([c.get_attribute("data-permission") for c in checks]),
        )

        for c in checks:
            if c.get_attribute("data-permission") == "sessions.read":
                c.check()
        page.click("#plugin-consent-save")
        page.wait_for_timeout(1200)
        body = page.evaluate(
            "() => JSON.stringify(pluginRuntime.installed[0].granted_permissions)"
        )
        check("权限确认已落库", body == '["sessions.read"]', body)

        # 授权后宿主会自动打开刚满足权限的 panel 页签，先切回插件中心再断言卡片。
        open_center(page, center)
        center.locator("[data-center-plugin-id]").first.wait_for(timeout=5000)
        check(
            "插件中心出现插件卡片",
            center.locator("[data-center-plugin-id]").first.is_visible(),
            center.locator("[data-center-plugin-id]").first.inner_text().replace("\n", " ")[:80],
        )

        check(
            "卡片状态用图标而非文字胶囊",
            center.locator(".tag-ok, .tag-muted, .tag-accent, .tag-warn").count() == 0,
        )
        check(
            "卡片状态为图标元素",
            center.locator("[data-center-plugin-id] .st").count() >= 1,
        )
        check(
            "卡片管理区为图标按钮",
            center.locator("[data-center-plugin-id] .icon-btn").count() == 4,
        )

        card_open = center.locator("[data-center-plugin-id] [data-center-open]")
        check(
            "未满足权限时插件中心无可用入口",
            card_open.count() == 0,
            center.locator("[data-center-plugin-id]").first.inner_text().replace("\n", " ")[:80],
        )

        center.locator('[data-center-action="detail"]').first.click()
        page.wait_for_selector("#plugin-modal:not([hidden])", timeout=5000)
        check(
            "详情弹窗展示三个区块",
            len(page.query_selector_all(".plugin-modal-section")) == 3,
        )
        page.wait_for_selector("#plugin-audit-body", timeout=5000)
        check(
            "详情弹窗展示能力使用记录",
            "尚未调用" in page.inner_text("#plugin-audit-body")
            or "授予" in page.inner_text("#plugin-audit-body"),
            page.inner_text("#plugin-audit-body").replace("\n", " ")[:60],
        )
        for c in page.query_selector_all("#plugin-modal-body [data-permission]"):
            c.check()
        page.click("#plugin-permissions-save")
        page.wait_for_timeout(1200)
        granted = page.evaluate(
            "() => pluginRuntime.installed[0].granted_permissions.join(',')"
        )
        check("详情内保存权限生效", granted == "sessions.read,llm.complete", granted)
        page.click("#plugin-modal-close")
        page.wait_for_timeout(300)
        open_center(page, center)
        open_buttons = center.locator("[data-center-plugin-id] [data-center-open]")
        open_labels = [
            open_buttons.nth(i).inner_text().strip() for i in range(open_buttons.count())
        ]
        check("授予权限后插件中心出现打开入口", open_labels == ["打开 稿件"], str(open_labels))

        # 授权满足 requires 后宿主会自动打开一次视图页签（syncPluginPanel 的 fresh 逻辑），
        # 先关掉它再点「打开」，验证手动打开能真正新增页签。
        page.click(".tab[data-id='e2e-demo:manuscript'] .close")
        page.wait_for_timeout(300)
        tabs_before_open = page.evaluate(
            "() => Array.from(document.querySelectorAll('#browser-tabs .tab')).map(t => t.dataset.id)"
        )
        center.locator("[data-center-plugin-id] [data-center-open]").first.click()
        page.wait_for_timeout(2500)
        tabs_after_open = page.evaluate(
            "() => Array.from(document.querySelectorAll('#browser-tabs .tab')).map(t => t.dataset.id)"
        )
        workspace_hidden = page.evaluate("() => document.getElementById('workspace').hidden")
        check(
            "打开在右侧新增页签",
            len(tabs_after_open) == len(tabs_before_open) + 1,
            str(tabs_after_open),
        )
        check("打开不影响中间对话区", workspace_hidden is False, str(workspace_hidden))
        view = page.frame_locator("#browser-frame")
        view.locator("#note-ai-panel-root").wait_for(timeout=5000)
        check("插件视图在隔离 iframe 内渲染", view.locator("#note-ai-panel-root").count() == 1)
        check("iframe 内不生成宿主 chrome", view.locator("#note-ai-chrome-header").count() == 0)
        check("iframe 内不生成宿主 footer", view.locator("#note-ai-chrome-footer").count() == 0)
        check(
            "iframe 内 header 只有插件自己的",
            view.locator("header").count() == 1,
            str(view.locator("header").count()),
        )

        open_center(page, center)
        center.locator('[data-center-action="run"]').first.click()
        page.wait_for_timeout(2500)
        running = page.evaluate("() => pluginRuntime.installed[0].running")
        check("启动按钮生效", running is True, str(running))

        open_center(page, center)
        center.locator('[data-center-action="toggle"]').first.click()
        page.wait_for_timeout(1500)
        enabled = page.evaluate("() => pluginRuntime.installed[0].enabled")
        has_disabled_icon = (
            center.locator("[data-center-plugin-id] .st-disabled").count() == 1
        )
        check(
            "停用后卡片状态更新",
            enabled is False and has_disabled_icon,
            "enabled=%s st-disabled=%d"
            % (enabled, center.locator("[data-center-plugin-id] .st-disabled").count()),
        )

        center.locator('[data-center-action="toggle"]').first.click()
        page.wait_for_timeout(1500)
        enabled = page.evaluate("() => pluginRuntime.installed[0].enabled")
        check("重新启用生效", enabled is True, str(enabled))

        # 重新启用会让宿主再次自动激活 panel 页签，卸载前同样先切回插件中心。
        open_center(page, center)
        center.locator('[data-center-action="uninstall"]').first.click()
        page.wait_for_selector("#confirm-modal:not([hidden])", timeout=5000)
        check("卸载弹出确认框", "卸载" in page.inner_text("#confirm-title"))
        page.click("#confirm-ok")
        page.wait_for_timeout(2000)
        center.locator(".empty").wait_for(timeout=5000)
        check("卸载后插件中心回到空状态", center.locator(".empty").is_visible())
        check("卸载后插件中心无可用入口", center.locator("[data-center-open]").count() == 0)

        tabs_after = page.evaluate(
            "() => document.querySelectorAll('#browser-tabs .tab').length"
        )
        check("插件中心页签始终保留", tabs_after == 1, str(tabs_after))

        check("无前端运行时错误", len(errors) == 0, "; ".join(errors[:3]))
        browser.close()

    failed = [r for r in results if not r[1]]
    print("\n汇总: %d/%d 通过" % (len(results) - len(failed), len(results)))
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main())