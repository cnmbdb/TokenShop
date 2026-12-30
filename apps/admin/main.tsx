import { BrandMark } from "./components/brand-mark";
import { Server } from "lucide-react";
import { Suppliers } from "./suppliers";
import { Store } from "lucide-react";
import { Plug } from "lucide-react";
import { useState, useEffect, lazy, Suspense } from "react";
import { createRoot } from "react-dom/client";
import { QueryClientProvider, QueryClient } from "@tanstack/react-query";
import {
  PanelLeft,
  Menu,
  Moon,
  Sun,
  Blocks,
  ScanLine,
  LayoutDashboard,
  Settings2,
  Users,
  Shield,
  ScrollText,
  Mail,
  Wallet,
} from "lucide-react";
import { Panel, Button, Separator, Switch, Breadcrumb, BreadcrumbList, BreadcrumbItem, BreadcrumbPage, BreadcrumbSeparator, LoadingRows, Notice } from "./components/ui";
import { cn } from "./utils";
import "./style.css";

import { Session, Account, LogoutButton, Management, type User } from "./identity";
const Settlement = lazy(() => import("./settlement").then(m=>({default:m.Settlement})));
const Pool = lazy(() => import("./pool").then((m) => ({ default: m.Pool })));
const Verify = lazy(() => import("./verify").then((m) => ({ default: m.Verify })));
const Integrations = lazy(() => import("./integrations").then((m) => ({ default: m.Integrations })));
const MailSettings = lazy(() => import("./mail-settings").then(m=>({default:m.MailSettings})));
const ExtensionSettings = lazy(() => import("./extension-settings").then(m=>({default:m.ExtensionSettings})));
const Gallery = lazy(() => import("./gallery").then((m) => ({ default: m.Gallery })));
const menus = [
  {
    perm: "verify.read",
    id: "overview",
    name: "工作台",
    icon: LayoutDashboard,
  },
  { perm: "verify.read", id: "verify", name: "来源核对", icon: ScanLine },
  { id: "pool", name: "算力资源池", icon: Server, perm: "pool.manage" },
  { id: "settlement", name: "托售结算", icon: Wallet, perm: "settlement.read" },
  { id: "users", name: "账号管理", icon: Users, perm: "users.read" },
  { id: "roles", name: "角色权限", icon: Shield, perm: "roles.manage" },
  {
    id: "suppliers",
    name: "供应商审核",
    icon: Store,
    perm: "suppliers.review",
  },
  { id: "audit", name: "审计日志", icon: ScrollText, perm: "audit.read" },
  {
    id: "integrations",
    name: "系统集成",
    icon: Plug,
    perm: "integrations.manage",
  },
  { perm: "mail.manage", id: "mail", name: "邮件设置", icon: Mail },
  { perm: "extensions.manage", id: "extensions", name: "插件管理", icon: Blocks },
  { perm: "roles.manage", id: "components", name: "组件库", icon: Blocks },
];
function usePreference(key: string) {
  const [value, set] = useState(
    () => localStorage.getItem("ts:" + key) === "true",
  );
  useEffect(
    () => localStorage.setItem("ts:" + key, String(value)),
    [key, value],
  );
  return [value, set] as const;
}
const hiddenMenus = new Set(["overview", "verify", "roles", "mail", "components"]);
function App({ user }: { user: User }) {
  const routes = menus.filter((m) => user.Permissions.includes(m.perm));
  const visibleRoutes = routes.filter(r=>!hiddenMenus.has(r.id));
  const [hash, setHash] = useState(location.hash);
  const page = routes.find((r) => "#/" + r.id === hash) ?? visibleRoutes[0];
  const [dark, setDark] = usePreference("dark");
  const [small, setSmall] = usePreference("collapsed");
  const [mobile, setMobile] = useState(false);
  useEffect(() => {
    document.documentElement.classList.toggle("dark", dark);
  }, [dark]);
  useEffect(() => {
    document.title = (page?.name ?? "管理后台") + " · TokenShop";
    window.scrollTo(0, 0);
  }, [page]);
  useEffect(() => {
    const change = () => setHash(location.hash);
    window.addEventListener("hashchange", change);
    return () => window.removeEventListener("hashchange", change);
  }, []);
  if (!page) return (
    <main className="mx-auto grid max-w-lg gap-4 p-5">
      <Notice title="没有可访问的后台页面">请联系管理员核对当前角色的权限。</Notice>
      <LogoutButton />
    </main>
  );
  const currentPage = page;
  function nav(compact = false) {
    return (
      <nav aria-label="主导航" className="space-y-1">
        {visibleRoutes.map(({ id, name, icon: Icon }, i) => (
          <div key={id}>
            {id === "components" && <Separator className="my-5" />}
            {!compact && (i === 0 || id === "components") && (
              <div className="mb-3 px-3 text-xs text-muted-foreground">
                {i ? "开发工具" : "平台管理"}
              </div>
            )}
            <a
              title={name}
              aria-label={name}
              aria-current={currentPage.id === id ? "page" : undefined}
              href={"#/" + id}
              onClick={() => setMobile(false)}
              className={cn(
                "flex h-11 items-center gap-3 rounded-lg px-3 font-medium text-muted-foreground hover:bg-muted aria-[current]:bg-accent aria-[current]:text-accent-foreground",
                compact && "justify-center",
              )}
            >
              <Icon size={18} />
              {!compact && name}
            </a>
          </div>
        ))}
      </nav>
    );
  }
  return (
    <div className="flex min-h-dvh">
      <aside
        className={cn(
          "sticky top-0 hidden h-dvh shrink-0 flex-col overflow-y-auto border-r bg-card md:flex",
          small ? "w-18" : "w-56",
        )}
      >
        <div className="flex h-16 shrink-0 items-center gap-2.5 border-b px-5 text-xl font-bold tracking-tight">
          <BrandMark label={small ? "TokenShop" : undefined} />
          {!small && "TokenShop"}
        </div>
        <div className="flex-1 px-3 py-7">{nav(small)}</div>
        <div
          className="flex items-center gap-3 border-t p-5 text-muted-foreground"
          title={user.Email}
        >
          <Account user={user} />
          {!small && <span className="truncate">{user.Role}</span>}
        </div>
      </aside>
      <div className="min-w-0 flex-1">
        <header className="sticky top-0 z-20 flex h-16 items-center gap-2 border-b bg-card px-4 md:px-7">
          <Button
            aria-label={small ? "展开侧栏" : "收起侧栏"}
            size="icon"
            variant="ghost"
            className="hidden md:inline-flex"
            onClick={() => setSmall(!small)}
          >
            <PanelLeft />
          </Button>
          <Panel
            open={mobile}
            onOpenChange={setMobile}
            title="TokenShop"
            side="left"
            trigger={
              <Button
                size="icon"
                variant="ghost"
                aria-label="打开导航"
                className="md:hidden"
              >
                <Menu />
              </Button>
            }
          >
            {nav()}
          </Panel>
          <Breadcrumb className="min-w-0">
            <BreadcrumbList className="flex-nowrap">
              <BreadcrumbItem className="hidden whitespace-nowrap sm:inline-flex">管理后台</BreadcrumbItem>
              <BreadcrumbSeparator className="hidden sm:block" />
              <BreadcrumbItem className="min-w-0"><BreadcrumbPage className="truncate font-semibold">{page.name}</BreadcrumbPage></BreadcrumbItem>
            </BreadcrumbList>
          </Breadcrumb>
          <div className="ml-auto flex items-center gap-1">
            <span className="text-xs text-muted-foreground md:hidden">
              <Account user={user} />
            </span>
            <Button
              variant="ghost"
              size="icon"
              aria-label="切换主题"
              onClick={() => setDark(!dark)}
            >
              {dark ? <Sun /> : <Moon />}
            </Button>
            <Panel
              title="界面偏好"
              trigger={
                <Button variant="ghost" size="icon" aria-label="界面偏好">
                  <Settings2 />
                </Button>
              }
            >
              <label className="flex justify-between">
                深色模式
                <Switch checked={dark} onCheckedChange={setDark} />
              </label>
              <label className="mt-5 hidden justify-between md:flex">
                折叠侧栏
                <Switch checked={small} onCheckedChange={setSmall} />
              </label>
              <p className="mt-5 text-xs text-muted-foreground">
                偏好设置仅保存在当前浏览器。
              </p>
            </Panel>
            <LogoutButton />
          </div>
        </header>
        <main className="mx-auto max-w-7xl space-y-6 p-4 py-7 lg:p-9">
          <Suspense fallback={<LoadingRows label="正在加载页面…" />}>
          {page.id === "pool" ? (
            <Pool />
          ) : page.id === "settlement" ? (
            <Settlement />
          ) : page.id === "suppliers" ? (
            <Suppliers user={user} review />
          ) : page.id === "mail" ? (
            <MailSettings />
          ) : page.id === "extensions" ? (
            <ExtensionSettings />
          ) : page.id === "integrations" ? (
            <Integrations />
          ) : ["users", "roles", "audit"].includes(page.id) ? (
            <Management key={page.id} page={page.id} user={user} />
          ) : page.id === "components" ? (
            <Gallery />
          ) : (
            <Verify key={page.id} overview={page.id === "overview"} />
          )}
          </Suspense>
        </main>
      </div>
    </div>
  );
}
createRoot(document.getElementById("root")!).render(
  <QueryClientProvider client={new QueryClient()}>
    <Session>{(user) => <App key={user.ID} user={user} />}</Session>
  </QueryClientProvider>,
);
