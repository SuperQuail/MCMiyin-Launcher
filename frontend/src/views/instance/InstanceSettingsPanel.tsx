import { useCallback, useEffect, useMemo, useRef, useState } from "react";

import { api } from "../../api/bridge";
import {
  INSTANCE_MEMORY_MAX,
  INSTANCE_MEMORY_MIN,
  JAVA_CUSTOM_VALUE,
  allocatedMemoryMb,
  gibText,
  hasDeviceMemory,
  initialManualMemory,
  isValidManualMemory,
  javaChoiceOf,
  memoryBarRatio,
  memoryExceedsAvailable,
  memoryModeOf,
  memoryPercentOf,
  memoryPercentToMb,
  memorySettingsPatch,
  memorySliderToMb,
  memorySliderValue,
  parseMemoryPercent,
  totalMemoryMb,
  type MemoryMode,
} from "../../api/instanceMemory";
import {
  quickPlayTargetLabel,
  quickPlayTargetPlaceholder,
  validateQuickPlay,
} from "../../api/quickPlay";
import {
  javaSourceLabel,
  joinJvmArgs,
  quickPlayOptions,
  splitJvmArgs,
  type InstanceSettings,
  type JavaRuntime,
  type QuickPlayType,
  type SystemMemory,
} from "../../api/types";
import { useI18n } from "../../i18n";
import { errorText, useAppState } from "../../state/AppState";
import { Button, Checkbox, Field, Select } from "../../ui";

/** 窗口边长的可填范围：0 表示不启用，其余取值与后端一致。 */
const WINDOW_MAX = 8192;

/** 非负整数输入 → 数值；非法时返回 `null`。 */
function parseCount(text: string): number | null {
  const value = text.trim();
  if (!value) return 0;
  const parsed = Number.parseInt(value, 10);
  if (!Number.isFinite(parsed) || parsed < 0) return null;
  return parsed;
}

/**
 * 实例独立设置（对齐 HMCL `GameSettingsPage` 的「游戏设置」）。
 *
 * 内存按「沿用全局 / 自动分配 / 手动」三选一，Java 从已探测的运行时里挑或填自定义路径；
 * 版本隔离、快速进入、参数与窗口尺寸与全局设置相互独立，保存后生效。
 */
export function InstanceSettingsPanel({
  instanceId,
  onSaved,
}: {
  instanceId: string;
  /** 保存成功后通知上层刷新实例详情。 */
  onSaved: () => void;
}) {
  const app = useAppState();
  const { notify } = app;
  const { t } = useI18n();
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [isolation, setIsolation] = useState(true);
  const [memoryMode, setMemoryMode] = useState<MemoryMode>("inherit");
  const [manualMemory, setManualMemory] = useState("");
  const [memoryPercent, setMemoryPercent] = useState("");
  const [javaPath, setJavaPath] = useState("");
  const [javaChoice, setJavaChoice] = useState("");
  const [javaCustom, setJavaCustom] = useState(false);
  const [jvmArgs, setJvmArgs] = useState("");
  const [gameArgs, setGameArgs] = useState("");
  const [width, setWidth] = useState("0");
  const [height, setHeight] = useState("0");
  const [quickPlay, setQuickPlay] = useState<QuickPlayType>("");
  const [quickTarget, setQuickTarget] = useState("");
  const [systemMemory, setSystemMemory] = useState<SystemMemory | null>(null);

  const runtimesRef = useRef<JavaRuntime[]>(app.javaRuntimes);
  runtimesRef.current = app.javaRuntimes;
  const runtimePaths = useMemo(() => app.javaRuntimes.map((item) => item.path), [app.javaRuntimes]);
  /** 设备总内存（MB），换算百分比时作基准；在渲染末尾同步。 */
  const totalMbRef = useRef(0);

  const applyForm = useCallback((next: InstanceSettings) => {
    setIsolation(next.version_isolation);
    setMemoryMode(memoryModeOf(next));
    const manual = next.max_memory_mb > 0 ? next.max_memory_mb : 0;
    setManualMemory(manual > 0 ? String(manual) : "");
    setMemoryPercent(manual > 0 ? String(memoryPercentOf(manual, totalMbRef.current)) : "");
    setJavaPath(next.java_path);
    const choice = javaChoiceOf(
      next.java_path,
      runtimesRef.current.map((item) => item.path),
    );
    setJavaCustom(choice === JAVA_CUSTOM_VALUE);
    setJavaChoice(choice === JAVA_CUSTOM_VALUE ? "" : choice);
    setJvmArgs(joinJvmArgs(next.jvm_args ?? []));
    setGameArgs(joinJvmArgs(next.game_args ?? []));
    setWidth(String(next.window_width));
    setHeight(String(next.window_height));
    setQuickPlay(next.quick_play_type);
    setQuickTarget(next.quick_play_target);
  }, []);

  useEffect(() => {
    let alive = true;
    setLoading(true);
    void (async () => {
      try {
        const next = await api.getInstanceSettings(instanceId);
        if (alive) applyForm(next);
      } catch (error) {
        if (alive) notify("error", t("instance.settings.loadFailed", { error: errorText(error) }));
      } finally {
        if (alive) setLoading(false);
      }
    })();
    return () => {
      alive = false;
    };
  }, [applyForm, instanceId, notify, t]);

  // 设备内存信息：读取失败不阻断表单，按「信息不可用」展示
  useEffect(() => {
    let alive = true;
    void (async () => {
      try {
        const memory = await api.getSystemMemory();
        if (alive) setSystemMemory(memory);
      } catch {
        if (alive) setSystemMemory(null);
      }
    })();
    return () => {
      alive = false;
    };
  }, []);

  // 运行时列表为空时拉一次，供 Java 下拉使用；读取失败也不重复请求
  const { javaRuntimes, javaLoading, refreshJavaRuntimes } = app;
  const requestedRuntimes = useRef(false);
  useEffect(() => {
    if (javaRuntimes.length > 0 || javaLoading || requestedRuntimes.current) return;
    requestedRuntimes.current = true;
    void refreshJavaRuntimes();
  }, [javaLoading, javaRuntimes.length, refreshJavaRuntimes]);

  // 运行时列表到达后校正 Java 选中项：不在列表里的路径归到「自定义路径」
  useEffect(() => {
    if (javaCustom || runtimePaths.length === 0) return;
    const value = javaPath.trim();
    if (value === "") return;
    if (runtimePaths.includes(value)) {
      if (javaChoice !== value) setJavaChoice(value);
      return;
    }
    setJavaCustom(true);
    setJavaChoice("");
  }, [javaChoice, javaCustom, javaPath, runtimePaths]);

  // 设备总内存到达后重算百分比草稿：换算基准由参考值换成实际总量
  const manualMode = memoryMode === "manual";
  useEffect(() => {
    if (!manualMode) return;
    const value = Number.parseInt(manualMemory, 10);
    if (!Number.isFinite(value) || value <= 0) return;
    setMemoryPercent(String(memoryPercentOf(value, totalMemoryMb(systemMemory?.total_bytes ?? 0))));
  }, [manualMode, systemMemory]);

  const percentValue = parseMemoryPercent(memoryPercent);
  const manualValue = parseCount(manualMemory);
  const percentInvalid = memoryMode === "manual" && percentValue === null;
  const manualValid =
    memoryMode !== "manual" ||
    (percentValue !== null && manualValue !== null && isValidManualMemory(manualValue));
  const manualError = !manualValid
    ? percentInvalid
      ? t("instance.settings.memoryPercentRange")
      : t("instance.settings.memoryRange", { min: INSTANCE_MEMORY_MIN, max: INSTANCE_MEMORY_MAX })
    : undefined;
  const widthValue = parseCount(width);
  const widthValid = widthValue !== null && widthValue <= WINDOW_MAX;
  const heightValue = parseCount(height);
  const heightValid = heightValue !== null && heightValue <= WINDOW_MAX;
  const quickError = validateQuickPlay(quickPlay, quickTarget);
  const valid = manualValid && widthValid && heightValid && !quickError;

  const autoAllocateMb = systemMemory?.auto_allocate_mb ?? 0;
  const allocatedMb = allocatedMemoryMb(
    memoryMode,
    manualValue ?? 0,
    app.settings.max_memory_mb,
    autoAllocateMb,
    app.settings.auto_memory,
  );
  const deviceMemory = systemMemory;
  const showMemoryBar = deviceMemory !== null && hasDeviceMemory(deviceMemory);
  const totalMb = totalMemoryMb(deviceMemory?.total_bytes ?? 0);
  totalMbRef.current = totalMb;
  const bar = deviceMemory ? memoryBarRatio(deviceMemory, allocatedMb) : { usedRatio: 0, allocRatio: 0 };
  const sliderValue = memorySliderValue(manualValue ?? 0, totalMb);
  const exceeded = deviceMemory !== null && memoryExceedsAvailable(deviceMemory, allocatedMb);
  const autoFallback = memoryMode === "auto" && autoAllocateMb === 0;

  const modeOptions = useMemo(
    () => [
      { value: "inherit", label: t("instance.settings.memoryModeInherit") },
      { value: "auto", label: t("instance.settings.memoryModeAuto") },
      { value: "manual", label: t("instance.settings.memoryModeManual") },
    ],
    [t],
  );

  const modeHint =
    memoryMode === "manual"
      ? t("instance.settings.memoryModeManualHint")
      : memoryMode === "auto"
        ? autoFallback
          ? t("instance.settings.memoryAutoFallback")
          : t("instance.settings.memoryModeAutoHint")
        : app.settings.auto_memory
          ? t("instance.settings.memoryModeInheritAutoHint")
          : t("instance.settings.memoryModeInheritHint");

  const javaOptions = useMemo(
    () => [
      { value: "", label: t("instance.settings.javaFollowGlobal") },
      ...app.javaRuntimes.map((item) => ({
        value: item.path,
        label: item.label || item.path,
        hint: javaSourceLabel(item.source),
      })),
      { value: JAVA_CUSTOM_VALUE, label: t("instance.settings.javaCustom") },
    ],
    [app.javaRuntimes, t],
  );

  function changeMemoryMode(next: MemoryMode): void {
    setMemoryMode(next);
    if (next === "manual") {
      const seed = initialManualMemory(manualValue ?? 0, app.settings.max_memory_mb, autoAllocateMb);
      setManualMemory(String(seed));
      setMemoryPercent(String(memoryPercentOf(seed, totalMb)));
    }
  }

  function changeSlider(value: number): void {
    const mb = memorySliderToMb(value, totalMb);
    setManualMemory(String(mb));
    setMemoryPercent(String(memoryPercentOf(mb, totalMb)));
  }

  function changePercent(text: string): void {
    setMemoryPercent(text);
    const parsed = parseMemoryPercent(text);
    if (parsed !== null) setManualMemory(String(memoryPercentToMb(parsed, totalMb)));
  }

  function changeJavaChoice(next: string): void {
    if (next === JAVA_CUSTOM_VALUE) {
      setJavaCustom(true);
      setJavaChoice("");
      return;
    }
    setJavaCustom(false);
    setJavaChoice(next);
    setJavaPath(next);
  }

  function resetToInherit(): void {
    applyForm({
      java_path: "",
      max_memory_mb: 0,
      auto_memory: null,
      jvm_args: null,
      game_args: null,
      window_width: 0,
      window_height: 0,
      version_isolation: true,
      quick_play_type: "",
      quick_play_target: "",
    });
  }

  async function save(): Promise<void> {
    if (!valid || saving) return;
    setSaving(true);
    try {
      const memory = memorySettingsPatch(memoryMode, manualValue ?? 0);
      const next: InstanceSettings = {
        java_path: javaPath.trim(),
        max_memory_mb: memory.max_memory_mb,
        auto_memory: memory.auto_memory,
        jvm_args: jvmArgs.trim() ? splitJvmArgs(jvmArgs) : null,
        game_args: gameArgs.trim() ? splitJvmArgs(gameArgs) : null,
        window_width: widthValue ?? 0,
        window_height: heightValue ?? 0,
        version_isolation: isolation,
        quick_play_type: quickPlay,
        quick_play_target: quickPlay === "" ? "" : quickTarget.trim(),
      };
      await api.saveInstanceSettings(instanceId, next);
      notify("success", t("instance.settings.saved"));
      onSaved();
    } catch (error) {
      notify("error", t("instance.settings.saveFailed", { error: errorText(error) }));
    } finally {
      setSaving(false);
    }
  }

  return (
    <section className="panel card inst-settings">
      <header className="inst-settings__head">
        <h4 className="panel__title">{t("instance.tab.settings")}</h4>
        <div className="inst-settings__actions">
          <Button onClick={resetToInherit}>{t("instance.settings.reset")}</Button>
          <Button variant="primary" loading={saving} disabled={!valid} onClick={() => void save()}>
            {t("common.save")}
          </Button>
        </div>
      </header>

      <div className="inst-settings__row">
        <div className="inst-settings__text">
          <span className="inst-settings__title">{t("instance.settings.isolation")}</span>
          <span className="inst-settings__sub">{t("instance.settings.isolationHint")}</span>
        </div>
        <Checkbox checked={isolation} disabled={loading} onChange={setIsolation}>
          {t("common.enable")}
        </Checkbox>
      </div>

      <div className="inst-mem">
        <div className="inst-mem__row">
          <div className="inst-mem__text">
            <span className="inst-mem__title">{t("instance.settings.memoryMode")}</span>
            <span className="inst-mem__sub">{modeHint}</span>
          </div>
          <Select
            value={memoryMode}
            options={modeOptions}
            disabled={loading}
            ariaLabel={t("instance.settings.memoryMode")}
            onChange={(value) => changeMemoryMode(value as MemoryMode)}
          />
        </div>

        {showMemoryBar && deviceMemory ? (
          <>
            <div className="inst-mem__bar" aria-hidden="true">
              <div className="inst-mem__track">
                <div
                  className="inst-mem__used"
                  style={{ width: (bar.usedRatio * 100).toFixed(2) + "%" }}
                />
                <div
                  className="inst-mem__alloc"
                  style={{ width: (bar.allocRatio * 100).toFixed(2) + "%" }}
                />
              </div>
            </div>
            <div className="inst-mem__labels">
              <span>
                {t("instance.settings.memoryUsed", {
                  used: gibText(deviceMemory.used_bytes),
                  total: gibText(deviceMemory.total_bytes),
                })}
              </span>
              <span className={exceeded ? "inst-mem__alloc-label inst-mem__alloc-label--over" : "inst-mem__alloc-label"}>
                {exceeded && deviceMemory.available_bytes >= 0
                  ? t("instance.settings.memoryAllocatedExceeded", {
                      allocated: gibText(allocatedMb * 1024 * 1024),
                      available: gibText(deviceMemory.available_bytes),
                    })
                  : t("instance.settings.memoryAllocated", {
                      allocated: gibText(allocatedMb * 1024 * 1024),
                    })}
              </span>
            </div>
          </>
        ) : (
          <span className="inst-mem__sub">{t("instance.settings.memoryUnavailable")}</span>
        )}

        {memoryMode === "manual" && (
          <div className="inst-mem__manual">
            <div className="inst-mem__slider">
              <input
                type="range"
                min={0}
                max={1}
                step={0.001}
                value={sliderValue}
                disabled={loading}
                aria-label={t("instance.settings.memoryModeManual")}
                onChange={(event) => changeSlider(Number(event.target.value))}
              />
              <span className="inst-mem__size">
                {t("instance.settings.memoryCapacity", { mb: manualValue ?? 0 })}
              </span>
            </div>
            <Field
              label={t("instance.settings.memoryShare")}
              row
              invalid={!manualValid}
              error={manualError}
              hint={t("instance.settings.memoryHint")}
            >
              <span className="inst-mem__percent-input">
                <input
                  type="number"
                  min={0}
                  max={100}
                  step={1}
                  value={memoryPercent}
                  disabled={loading}
                  onChange={(event) => changePercent(event.target.value)}
                />
                <span className="inst-mem__unit" aria-hidden="true">
                  %
                </span>
              </span>
            </Field>
          </div>
        )}
      </div>

      <div className="inst-settings__row">
        <div className="inst-settings__text">
          <span className="inst-settings__title">{t("instance.settings.java")}</span>
          <span className="inst-settings__sub">{t("instance.settings.javaHint")}</span>
        </div>
        <Select
          value={javaCustom ? JAVA_CUSTOM_VALUE : javaChoice}
          options={javaOptions}
          disabled={loading}
          ariaLabel={t("instance.settings.java")}
          onChange={changeJavaChoice}
        />
      </div>

      {javaCustom && (
        <Field label={t("settings.games.javaPath")} row hint={t("instance.settings.inheritHint")}>
          <input
            type="text"
            placeholder={t("instance.settings.javaCustomPlaceholder")}
            value={javaPath}
            disabled={loading}
            onChange={(event) => setJavaPath(event.target.value)}
          />
        </Field>
      )}

      <div className="inst-settings__row">
        <div className="inst-settings__text">
          <span className="inst-settings__title">{t("instance.settings.quickPlay")}</span>
          <span className="inst-settings__sub">{t("instance.settings.quickPlayHint")}</span>
        </div>
        <Select
          value={quickPlay}
          options={quickPlayOptions()}
          disabled={loading}
          ariaLabel={t("instance.settings.quickPlay")}
          onChange={(value) => {
            const next = value as QuickPlayType;
            setQuickPlay(next);
            if (next === "") setQuickTarget("");
          }}
        />
      </div>

      {quickPlay !== "" && (
        <Field
          label={quickPlayTargetLabel(quickPlay)}
          row
          invalid={Boolean(quickError)}
          error={quickError || undefined}
        >
          <input
            type="text"
            placeholder={quickPlayTargetPlaceholder(quickPlay)}
            value={quickTarget}
            disabled={loading}
            onChange={(event) => setQuickTarget(event.target.value)}
          />
        </Field>
      )}

      <Field label={t("settings.games.jvmArgs")} row hint={t("instance.settings.argsHint")}>
        <input
          type="text"
          placeholder="-XX:+UseG1GC"
          value={jvmArgs}
          disabled={loading}
          onChange={(event) => setJvmArgs(event.target.value)}
        />
      </Field>

      <Field label={t("instance.settings.gameArgs")} row hint={t("instance.settings.argsHint")}>
        <input
          type="text"
          placeholder="--demo"
          value={gameArgs}
          disabled={loading}
          onChange={(event) => setGameArgs(event.target.value)}
        />
      </Field>

      <div className="inst-settings__pair">
        <Field
          label={t("instance.settings.width")}
          row
          invalid={!widthValid}
          error={widthValid ? undefined : t("instance.settings.windowRange", { max: WINDOW_MAX })}
          hint={t("instance.settings.windowHint")}
        >
          <input
            type="number"
            min={0}
            max={WINDOW_MAX}
            step={10}
            value={width}
            disabled={loading}
            onChange={(event) => setWidth(event.target.value)}
          />
        </Field>
        <Field
          label={t("instance.settings.height")}
          row
          invalid={!heightValid}
          error={heightValid ? undefined : t("instance.settings.windowRange", { max: WINDOW_MAX })}
          hint={t("instance.settings.windowHint")}
        >
          <input
            type="number"
            min={0}
            max={WINDOW_MAX}
            step={10}
            value={height}
            disabled={loading}
            onChange={(event) => setHeight(event.target.value)}
          />
        </Field>
      </div>
    </section>
  );
}
