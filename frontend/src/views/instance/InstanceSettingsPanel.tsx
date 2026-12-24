import { useCallback, useEffect, useState } from "react";

import { api } from "../../api/bridge";
import {
  quickPlayTargetLabel,
  quickPlayTargetPlaceholder,
  validateQuickPlay,
} from "../../api/quickPlay";
import {
  joinJvmArgs,
  quickPlayOptions,
  splitJvmArgs,
  type InstanceSettings,
  type QuickPlayType,
} from "../../api/types";
import { useI18n } from "../../i18n";
import { errorText, useAppState } from "../../state/AppState";
import { Button, Checkbox, Field, Select } from "../../ui";

/** 最大内存的可填范围（MB）：0 表示沿用全局设置，其余取值与后端一致。 */
const MEMORY_MIN = 256;
const MEMORY_MAX = 65536;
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
 * 每一项都可以继承全局设置：内存与窗口填 0、Java 路径留空、参数留空都表示沿用全局。
 * 「恢复全局默认」把表单复位为继承值，保存后才生效。
 */
export function InstanceSettingsPanel({
  instanceId,
  onSaved,
}: {
  instanceId: string;
  /** 保存成功后通知上层刷新实例详情。 */
  onSaved: () => void;
}) {
  const { notify } = useAppState();
  const { t } = useI18n();
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [isolation, setIsolation] = useState(true);
  const [memory, setMemory] = useState("0");
  const [javaPath, setJavaPath] = useState("");
  const [jvmArgs, setJvmArgs] = useState("");
  const [gameArgs, setGameArgs] = useState("");
  const [width, setWidth] = useState("0");
  const [height, setHeight] = useState("0");
  const [quickPlay, setQuickPlay] = useState<QuickPlayType>("");
  const [quickTarget, setQuickTarget] = useState("");

  const applyForm = useCallback((next: InstanceSettings) => {
    setIsolation(next.version_isolation);
    setMemory(String(next.max_memory_mb));
    setJavaPath(next.java_path);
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

  const memoryValue = parseCount(memory);
  const memoryValid =
    memoryValue !== null && (memoryValue === 0 || (memoryValue >= MEMORY_MIN && memoryValue <= MEMORY_MAX));
  const widthValue = parseCount(width);
  const widthValid = widthValue !== null && widthValue <= WINDOW_MAX;
  const heightValue = parseCount(height);
  const heightValid = heightValue !== null && heightValue <= WINDOW_MAX;
  const quickError = validateQuickPlay(quickPlay, quickTarget);
  const valid = memoryValid && widthValid && heightValid && !quickError;

  function resetToInherit(): void {
    applyForm({
      java_path: "",
      max_memory_mb: 0,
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
      const next: InstanceSettings = {
        java_path: javaPath.trim(),
        max_memory_mb: memoryValue ?? 0,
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

      <Field
        label={t("settings.games.maxMemory")}
        row
        invalid={!memoryValid}
        error={
          memoryValid
            ? undefined
            : t("instance.settings.memoryRange", { min: MEMORY_MIN, max: MEMORY_MAX })
        }
        hint={t("instance.settings.memoryHint")}
      >
        <input
          type="number"
          min={0}
          max={MEMORY_MAX}
          step={256}
          value={memory}
          disabled={loading}
          onChange={(event) => setMemory(event.target.value)}
        />
      </Field>

      <Field label={t("settings.games.javaPath")} row hint={t("instance.settings.inheritHint")}>
        <input
          type="text"
          placeholder="C:\\Program Files\\Java\\jdk-21\\bin\\javaw.exe"
          value={javaPath}
          disabled={loading}
          onChange={(event) => setJavaPath(event.target.value)}
        />
      </Field>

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
