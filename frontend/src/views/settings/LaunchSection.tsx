import { useEffect, useState } from "react";

import {
  LAUNCH_METASPACE_RANGE,
  LAUNCH_MIN_MEMORY_RANGE,
  processPriorityOptions,
  type ProcessPriority,
} from "../../api/types";
import { useI18n } from "../../i18n";
import { useAppState } from "../../state/AppState";
import { Checkbox, Field, Select } from "../../ui";
import { SettingGroup, SettingRow } from "./rows";

/** 非负整数输入 → 数值；空串按 0 处理，非法输入返回 `null`。 */
function parseCount(text: string): number | null {
  const value = text.trim();
  if (!value) return 0;
  const parsed = Number.parseInt(value, 10);
  if (!Number.isFinite(parsed) || parsed < 0) return null;
  return parsed;
}

/**
 * 设置页的「启动」分区（对应 `settings.launch`，文案取自 HMCL 的高级设置）：
 * 启动参数调优、初始内存与元空间、启动前后命令、进程优先级与 javaw。
 *
 * 数值与文本输入在失焦或回车时提交；越界的输入不提交并在行内提示范围。
 */
export function LaunchSection() {
  const app = useAppState();
  const { t } = useI18n();
  const launch = app.settings.launch;

  const [minMemory, setMinMemory] = useState(String(launch.min_memory_mb));
  const [metaspace, setMetaspace] = useState(String(launch.metaspace_mb));
  const [preCommand, setPreCommand] = useState(launch.pre_command);
  const [postCommand, setPostCommand] = useState(launch.post_command);

  // 后端设置变化（首次读取或在别处修改）时同步草稿
  useEffect(() => {
    setMinMemory(String(launch.min_memory_mb));
    setMetaspace(String(launch.metaspace_mb));
    setPreCommand(launch.pre_command);
    setPostCommand(launch.post_command);
  }, [launch.min_memory_mb, launch.metaspace_mb, launch.pre_command, launch.post_command]);

  const maxMemory = app.settings.max_memory_mb;
  const minMemoryNumber = parseCount(minMemory);
  const minMemoryValid =
    minMemoryNumber !== null &&
    (minMemoryNumber === 0 ||
      (minMemoryNumber >= LAUNCH_MIN_MEMORY_RANGE.min &&
        minMemoryNumber <= LAUNCH_MIN_MEMORY_RANGE.max &&
        (maxMemory <= 0 || minMemoryNumber <= maxMemory)));

  const metaspaceNumber = parseCount(metaspace);
  const metaspaceValid =
    metaspaceNumber !== null &&
    (metaspaceNumber === 0 ||
      (metaspaceNumber >= LAUNCH_METASPACE_RANGE.min && metaspaceNumber <= LAUNCH_METASPACE_RANGE.max));

  function commit(patch: Partial<typeof launch>): void {
    void app.patchSettings({ launch: { ...launch, ...patch } });
  }

  function commitMinMemory(): void {
    if (!minMemoryValid || minMemoryNumber === null || minMemoryNumber === launch.min_memory_mb) return;
    commit({ min_memory_mb: minMemoryNumber });
  }

  function commitMetaspace(): void {
    if (!metaspaceValid || metaspaceNumber === null || metaspaceNumber === launch.metaspace_mb) return;
    commit({ metaspace_mb: metaspaceNumber });
  }

  function commitPreCommand(): void {
    const next = preCommand.trim();
    if (next === launch.pre_command) return;
    commit({ pre_command: next });
  }

  function commitPostCommand(): void {
    const next = postCommand.trim();
    if (next === launch.post_command) return;
    commit({ post_command: next });
  }

  return (
    <SettingGroup title={t("settings.launch.group")}>
      <div className="set-list card">
        <SettingRow title={t("settings.launch.tuning")} sub={t("settings.launch.tuningHint")}>
          <Checkbox checked={launch.tuning} onChange={(checked) => commit({ tuning: checked })}>
            {t("common.enable")}
          </Checkbox>
        </SettingRow>

        <SettingRow
          title={t("settings.launch.minMemory")}
          sub={
            minMemoryValid
              ? t("settings.launch.memoryHint")
              : t("settings.launch.minMemoryRange", {
                  min: LAUNCH_MIN_MEMORY_RANGE.min,
                  max: LAUNCH_MIN_MEMORY_RANGE.max,
                })
          }
        >
          <Field invalid={!minMemoryValid}>
            <input
              type="number"
              min={0}
              max={LAUNCH_MIN_MEMORY_RANGE.max}
              step={128}
              value={minMemory}
              onChange={(event) => setMinMemory(event.target.value)}
              onBlur={commitMinMemory}
              onKeyDown={(event) => {
                if (event.key === "Enter") commitMinMemory();
              }}
            />
          </Field>
        </SettingRow>

        <SettingRow
          title={t("settings.launch.metaspace")}
          sub={
            metaspaceValid
              ? t("settings.launch.memoryHint")
              : t("settings.launch.metaspaceRange", {
                  min: LAUNCH_METASPACE_RANGE.min,
                  max: LAUNCH_METASPACE_RANGE.max,
                })
          }
        >
          <Field invalid={!metaspaceValid}>
            <input
              type="number"
              min={0}
              max={LAUNCH_METASPACE_RANGE.max}
              step={64}
              value={metaspace}
              onChange={(event) => setMetaspace(event.target.value)}
              onBlur={commitMetaspace}
              onKeyDown={(event) => {
                if (event.key === "Enter") commitMetaspace();
              }}
            />
          </Field>
        </SettingRow>

        <SettingRow title={t("settings.launch.preCommand")} sub={t("settings.launch.commandHint")}>
          <Field>
            <input
              type="text"
              placeholder={t("settings.launch.preCommandPlaceholder")}
              value={preCommand}
              onChange={(event) => setPreCommand(event.target.value)}
              onBlur={commitPreCommand}
              onKeyDown={(event) => {
                if (event.key === "Enter") commitPreCommand();
              }}
            />
          </Field>
        </SettingRow>

        <SettingRow title={t("settings.launch.postCommand")} sub={t("settings.launch.commandHint")}>
          <Field>
            <input
              type="text"
              placeholder={t("settings.launch.postCommandPlaceholder")}
              value={postCommand}
              onChange={(event) => setPostCommand(event.target.value)}
              onBlur={commitPostCommand}
              onKeyDown={(event) => {
                if (event.key === "Enter") commitPostCommand();
              }}
            />
          </Field>
        </SettingRow>

        <SettingRow title={t("settings.launch.priority")}>
          <Select
            value={launch.process_priority}
            options={processPriorityOptions().map((item) => ({
              value: item.value,
              label: item.label,
              hint: item.hint,
            }))}
            ariaLabel={t("settings.launch.priority")}
            onChange={(value) => commit({ process_priority: value as ProcessPriority })}
          />
        </SettingRow>

        <SettingRow title={t("settings.launch.javaw")} sub={t("settings.launch.javawHint")}>
          <Checkbox checked={launch.use_javaw} onChange={(checked) => commit({ use_javaw: checked })}>
            {t("common.enable")}
          </Checkbox>
        </SettingRow>
      </div>
    </SettingGroup>
  );
}
