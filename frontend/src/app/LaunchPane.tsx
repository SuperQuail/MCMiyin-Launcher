import { useCallback, useEffect, useRef, useState } from "react";

import { DECOR, loaderIcon } from "../api/art";
import { api } from "../api/bridge";
import { cycleInstanceId, instanceSubtitle, pickLatestReleaseVersion } from "../api/instances";
import { isLaunching } from "../api/launch";
import { useI18n } from "../i18n";
import { errorText, useAppState } from "../state/AppState";
import { Button } from "../ui";
import { Icon } from "./icons";

/**
 * 右下角悬浮的启动区（对齐 HMCL `MainPage` 的 `launchPane`）。
 *
 * - 左边大按钮：选中了实例就是「启动游戏」（副标题是实例名），点了调 `LaunchInstance`；
 *   没选实例是「开始游戏」—— 点了自动安装最新的正式版（对齐 HMCL `launchNoGame`），
 *   装完自动选中并启动；安装中显示「安装游戏」。
 * - 右边箭头按钮：展开实例选择菜单（对齐 HMCL `GameListPopupMenu`）。
 * - 滚轮在启动区上滚动按实例顺序循环切换；右键同样展开实例选择菜单。
 *
 * 两个按钮都是控件层的 `Button`，外形来自外层 `.launch__go` / `.launch__more` 的布局 CSS。
 */
export function LaunchPane() {
  const app = useAppState();
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  const [picking, setPicking] = useState(false);
  const box = useRef<HTMLDivElement | null>(null);
  const instance = app.selectedInstance;
  const installing = app.install?.status === "running";
  const launching = isLaunching(instance ? app.launches[instance.id] : undefined);

  // 菜单打开时：点外面 / Esc 关闭
  useEffect(() => {
    if (!open) return;
    const onDown = (event: MouseEvent) => {
      if (box.current?.contains(event.target as Node)) return;
      setOpen(false);
    };
    const onKey = (event: KeyboardEvent) => {
      if (event.key === "Escape") setOpen(false);
    };
    document.addEventListener("mousedown", onDown);
    window.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("mousedown", onDown);
      window.removeEventListener("keydown", onKey);
    };
  }, [open]);

  // 滚轮切换实例（对齐 HMCL `FXUtils.onScroll`）：要 preventDefault 只能挂非被动监听
  const { instances, selectInstance } = app;
  const selectedId = app.selectedInstance?.id ?? "";
  useEffect(() => {
    const node = box.current;
    if (!node) return;
    const onWheel = (event: WheelEvent) => {
      // 菜单本身可滚动（实例较多时），此时不切换实例
      if ((event.target as HTMLElement | null)?.closest(".launch__menu")) return;
      if (instances.length === 0) return;
      event.preventDefault();
      const next = cycleInstanceId(instances, selectedId, event.deltaY);
      if (next) void selectInstance(next);
    };
    node.addEventListener("wheel", onWheel, { passive: false });
    return () => node.removeEventListener("wheel", onWheel);
  }, [instances, selectedId, selectInstance]);

  const launch = useCallback(async () => {
    if (instance) {
      void app.launchInstance(instance.id);
      return;
    }
    // 安装进行中：重新打开安装弹窗，不重复发起
    if (installing) {
      if (app.install) app.openInstallDialog(app.install.versionId);
      return;
    }
    if (picking) return;
    setPicking(true);
    try {
      const versionId = pickLatestReleaseVersion(await api.listGameVersions());
      if (!versionId) {
        app.notify("warning", t("app.launch.noVersion"));
        return;
      }
      // 先发起安装再打开弹窗：同一帧内两个状态同时更新，弹窗直接呈现进度
      void app.startInstall(versionId, { select: true, launch: true });
      app.openInstallDialog(versionId);
    } catch (error) {
      app.notify("error", t("app.launch.manifestFailed", { error: errorText(error) }));
    } finally {
      setPicking(false);
    }
  }, [app, instance, installing, picking, t]);

  const title = instance
    ? t("app.launch.start")
    : installing
      ? t("app.launch.installing")
      : t("app.launch.startEmpty");

  return (
    <div className="launch" ref={box}>
      {open && (
        <ul className="launch__menu" role="menu">
          {app.instances.length === 0 ? (
            <li className="launch__menu-empty">{t("app.launch.noInstances")}</li>
          ) : (
            app.instances.map((item) => (
              <li key={item.id} className="launch__menu-item">
                <Button
                  variant="text"
                  onClick={() => {
                    setOpen(false);
                    void app.selectInstance(item.id);
                  }}
                >
                  <span className="launch__menu-icon">
                    <img
                      src={item.icon ?? loaderIcon(item.loader) ?? DECOR.craftTable}
                      alt=""
                      aria-hidden="true"
                      onError={(event) => {
                        event.currentTarget.src = DECOR.craftTable;
                      }}
                    />
                  </span>
                  <span className="launch__menu-text">
                    <span className="launch__menu-name">{item.name}</span>
                    <span className="launch__menu-sub">{instanceSubtitle(item)}</span>
                  </span>
                </Button>
              </li>
            ))
          )}
        </ul>
      )}

      <div
        className="launch__bar"
        onContextMenu={(event) => {
          // 右键 = 打开实例选择菜单（对齐 HMCL 的 secondary click）
          event.preventDefault();
          setOpen((value) => !value);
        }}
      >
        <div className="launch__go">
          <Button
            variant="primary"
            size="lg"
            loading={picking || launching}
            title={instance ? undefined : t("app.launch.startEmptyTip")}
            onClick={() => void launch()}
          >
            <span className="launch__go-text">
              <span className="launch__go-title">{title}</span>
              {instance && <span className="launch__go-sub">{instance.name}</span>}
            </span>
          </Button>
        </div>

        <div className={"launch__more" + (open ? " launch__more--on" : "")}>
          <Button
            variant="outline"
            title={t("app.launch.switchInstance")}
            onClick={() => setOpen((value) => !value)}
          >
            <Icon name="caret" />
          </Button>
        </div>
      </div>
    </div>
  );
}
