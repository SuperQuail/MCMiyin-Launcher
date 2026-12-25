import { useEffect, useState } from "react";

import { formatBytes } from "../../api/art";
import {
  JAVA_IMAGE_OPTIONS,
  JAVA_MAJOR_RANGE,
  javaPhaseLabel,
  javaSourceLabel,
  type JavaImageType,
} from "../../api/types";
import { useI18n } from "../../i18n";
import { useAppState } from "../../state/AppState";
import { Button, Field, Progress, Select } from "../../ui";
import { SettingGroup } from "./rows";

/**
 * 设置页的「Java 管理」分区：可用运行时列表、手动添加、打开管理目录与自动下载。
 *
 * 运行时列表与下载状态来自 AppState（`ListJavaRuntimes` 与 `java:*` 事件），
 * 进入分区时读取一次；每个运行时可以把全局 Java 设为它（写 `settings.java_path`），
 * 系统探测到的 Java 不能移除（与 Go 侧 `RemoveJava` 一致）。
 */
export function JavaSection() {
  const app = useAppState();
  const { t } = useI18n();
  const [path, setPath] = useState("");
  const [adding, setAdding] = useState(false);
  const [major, setMajor] = useState("21");
  const [image, setImage] = useState<JavaImageType>("jre");

  useEffect(() => {
    void app.refreshJavaRuntimes();
  }, [app.refreshJavaRuntimes]);

  const majorNumber = Number.parseInt(major, 10);
  const majorValid =
    Number.isFinite(majorNumber) &&
    majorNumber >= JAVA_MAJOR_RANGE.min &&
    majorNumber <= JAVA_MAJOR_RANGE.max;
  const install = app.javaInstall;
  const downloading = install?.status === "running";

  async function addPath(): Promise<void> {
    const target = path.trim();
    if (!target || adding) return;
    setAdding(true);
    const ok = await app.addJavaPath(target);
    setAdding(false);
    // 失败时保留输入，便于修改路径后重试
    if (ok) setPath("");
  }

  const installTitle = install
    ? install.status === "failed"
      ? t("settings.java.downloadFailed")
      : t("settings.java.progressTitle", { phase: javaPhaseLabel(install.phase), major: install.major })
    : "";

  return (
    <SettingGroup title={t("settings.java.group")}>
      <div className="set-list card">
        <div className="set-item set-item--stack">
          <div className="set-item__text">
            <span className="set-item__title">{t("settings.java.installed")}</span>
          </div>
          {app.javaRuntimes.length === 0 ? (
            <p className="set-hint">
              {app.javaLoading ? t("common.loading") : t("settings.java.notFound")}
            </p>
          ) : (
            <ul className="java-list">
              {app.javaRuntimes.map((item) => {
                const inUse = app.settings.java_path.trim() === item.path;
                return (
                <li key={item.path} className="java-row">
                  <span className="java-row__text">
                    <span className="java-row__name">
                      <span className="java-row__label">{item.label}</span>
                      <span className="tag">{javaSourceLabel(item.source)}</span>
                    </span>
                    <span className="java-row__sub">
                      {[item.vendor, item.arch].filter(Boolean).join(" · ")}
                    </span>
                    <span className="java-row__path" title={item.path}>
                      {item.path}
                    </span>
                  </span>
                  <Button
                    variant="text"
                    disabled={inUse}
                    onClick={() => void app.patchSettings({ java_path: item.path })}
                  >
                    {inUse ? t("settings.java.inUse") : t("settings.java.use")}
                  </Button>
                  <Button
                    variant="text"
                    disabled={item.source === "detected"}
                    title={item.source === "detected" ? t("settings.java.removeBlocked") : undefined}
                    onClick={() => void app.removeJava(item.path)}
                  >
                    {t("common.remove")}
                  </Button>
                </li>
                );
              })}
            </ul>
          )}
          <div className="row-actions">
            <Button variant="tonal" loading={app.javaLoading} onClick={() => void app.refreshJavaRuntimes()}>
              {t("common.refresh")}
            </Button>
            <Button variant="tonal" onClick={() => void app.openJavaFolder()}>
              {t("settings.java.openFolder")}
            </Button>
          </div>
        </div>

        <div className="set-item set-item--stack">
          <div className="set-item__text">
            <span className="set-item__title">{t("settings.java.add")}</span>
            <span className="set-item__sub">{t("settings.java.addHint")}</span>
          </div>
          <div className="dl-add">
            <Field>
              <input
                type="text"
                placeholder="C:\\Program Files\\Java\\jdk-21\\bin\\javaw.exe"
                value={path}
                onChange={(event) => setPath(event.target.value)}
                onKeyDown={(event) => {
                  if (event.key === "Enter") void addPath();
                }}
              />
            </Field>
            <Button
              variant="primary"
              loading={adding}
              disabled={!path.trim()}
              onClick={() => void addPath()}
            >
              {t("common.add")}
            </Button>
          </div>
        </div>

        <div className="set-item set-item--stack">
          <div className="set-item__text">
            <span className="set-item__title">{t("settings.java.download")}</span>
            <span className="set-item__sub">
              {t("settings.java.downloadHint", {
                min: JAVA_MAJOR_RANGE.min,
                max: JAVA_MAJOR_RANGE.max,
              })}
            </span>
          </div>
          <div className="dl-add java-download">
            <Field
              invalid={!majorValid}
              error={
                majorValid
                  ? undefined
                  : t("settings.java.majorRange", {
                      min: JAVA_MAJOR_RANGE.min,
                      max: JAVA_MAJOR_RANGE.max,
                    })
              }
            >
              <input
                type="number"
                min={JAVA_MAJOR_RANGE.min}
                max={JAVA_MAJOR_RANGE.max}
                step={1}
                value={major}
                disabled={downloading}
                onChange={(event) => setMajor(event.target.value)}
              />
            </Field>
            <Select
              value={image}
              options={JAVA_IMAGE_OPTIONS}
              disabled={downloading}
              ariaLabel={t("settings.java.imageType")}
              onChange={(value) => setImage(value as JavaImageType)}
            />
            <Button
              variant="primary"
              loading={downloading}
              disabled={!majorValid}
              onClick={() => void app.installJava(majorNumber, image)}
            >
              {t("common.download")}
            </Button>
          </div>

          {install && (
            <div className="java-progress">
              <Progress
                label={installTitle}
                detail={
                  install.total > 0
                    ? formatBytes(install.done) + " / " + formatBytes(install.total)
                    : install.message
                }
                value={
                  install.total > 0 ? Math.min(100, (install.done / install.total) * 100) : null
                }
              />
              {downloading && (
                <Button onClick={() => void app.cancelJavaInstall()}>{t("common.cancel")}</Button>
              )}
              {install.status === "failed" && install.error && (
                <p className="set-hint">{install.error}</p>
              )}
            </div>
          )}
        </div>
      </div>
    </SettingGroup>
  );
}
