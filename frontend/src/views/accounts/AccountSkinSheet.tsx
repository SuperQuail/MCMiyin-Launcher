import { useCallback, useEffect, useState } from "react";

import { api } from "../../api/bridge";
import {
  normalizeSkinModel,
  offlineSkinSourceOptions,
  skinModelOptions,
  type Account,
  type AccountSkin,
  type OfflineSkinSource,
  type SkinModel,
} from "../../api/types";
import { useI18n } from "../../i18n";
import { errorText, useAppState } from "../../state/AppState";
import { Button, Field, Progress, Select, Sheet } from "../../ui";
import "./accounts.css";

/**
 * 账号皮肤弹窗（对齐 HMCL 的账号皮肤面板）。
 *
 * 离线账号选皮肤来源（默认 / Steve / Alex / 本地图片 / LittleSkin / CustomSkinLoader）与模型；
 * 微软与外置账号按服务器的可上传能力给出上传入口。上方预览来自 `GetAccountSkin`，
 * 没有皮肤图片时给出占位文字。
 */
export function AccountSkinSheet({
  account,
  onClose,
  onChanged,
}: {
  account: Account;
  onClose: () => void;
  /** 皮肤变更后通知外层：头像缓存作废，重新拉取。 */
  onChanged: () => void;
}) {
  const app = useAppState();
  const { t } = useI18n();
  const offline = account.type === "offline";

  const [skin, setSkin] = useState<AccountSkin | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  const [source, setSource] = useState<OfflineSkinSource>("default");
  const [model, setModel] = useState<SkinModel>("wide");
  const [localPath, setLocalPath] = useState("");
  const [cslApi, setCslApi] = useState("");

  /** 非离线账号能否上传皮肤（`CanUploadAccountSkin`）。 */
  const [canUpload, setCanUpload] = useState(false);
  const [uploadModel, setUploadModel] = useState("");
  const [uploadPath, setUploadPath] = useState("");

  const load = useCallback(async () => {
    setLoading(true);
    setError("");
    try {
      const value = await api.getAccountSkin(account.id);
      setSkin(value);
      setModel(normalizeSkinModel(value.model));
      if (value.offline && value.source !== "default") {
        const known = offlineSkinSourceOptions().some((item) => item.value === value.source);
        setSource(known ? (value.source as OfflineSkinSource) : "default");
      }
    } catch (failure) {
      setError(errorText(failure));
      setSkin(null);
    } finally {
      setLoading(false);
    }
  }, [account.id]);

  useEffect(() => {
    void load();
  }, [load]);

  useEffect(() => {
    if (offline) return;
    let alive = true;
    void api
      .canUploadAccountSkin(account.id)
      .then((value) => {
        if (alive) setCanUpload(value);
      })
      .catch(() => {
        if (alive) setCanUpload(false);
      });
    return () => {
      alive = false;
    };
  }, [account.id, offline]);

  async function run(action: () => Promise<void>, done: string): Promise<void> {
    if (busy) return;
    setBusy(true);
    setError("");
    try {
      await action();
      app.notify("success", done);
      onChanged();
      await load();
    } catch (failure) {
      setError(errorText(failure));
    } finally {
      setBusy(false);
    }
  }

  /** 打开文件选择框选皮肤图片；取消时保持原值。 */
  async function pick(into: "local" | "upload"): Promise<void> {
    try {
      const picked = await api.pickSkinFile();
      if (!picked) return;
      if (into === "local") setLocalPath(picked);
      else setUploadPath(picked);
    } catch (failure) {
      setError(errorText(failure));
    }
  }

  const canApply =
    source !== "local" || localPath.trim() !== ""
      ? source !== "custom_skin_loader_api" || cslApi.trim() !== ""
      : false;

  return (
    <Sheet
      className="skin-sheet"
      title={t("accounts.skin.title", { name: account.name })}
      onClose={onClose}
      actions={<Button onClick={onClose}>{t("common.close")}</Button>}
    >
      <div className="skin-form">
        <div className="skin-preview">
          {loading ? (
            <div className="skin-preview__loading">
              <Progress value={null} />
            </div>
          ) : skin?.data_uri ? (
            <img
              className="skin-preview__image"
              src={skin.data_uri}
              alt={t("accounts.skin.preview")}
            />
          ) : (
            <p className="skin-preview__empty">{t("accounts.skin.empty")}</p>
          )}
        </div>

        {offline ? (
          <>
            <div className="skin-row">
              <span className="skin-row__label">{t("accounts.skin.source")}</span>
              <Select
                value={source}
                options={offlineSkinSourceOptions()}
                ariaLabel={t("accounts.skin.source")}
                onChange={(value) => setSource(value as OfflineSkinSource)}
              />
            </div>

            {source === "local" && (
              <div className="skin-row">
                <span className="skin-row__label">{t("accounts.skin.localPath")}</span>
                <Field>
                  <input
                    type="text"
                    value={localPath}
                    onChange={(event) => setLocalPath(event.target.value)}
                  />
                </Field>
                <Button variant="tonal" onClick={() => void pick("local")}>
                  {t("accounts.skin.pick")}
                </Button>
              </div>
            )}

            {source === "custom_skin_loader_api" && (
              <div className="skin-row">
                <span className="skin-row__label">{t("accounts.skin.cslApi")}</span>
                <Field>
                  <input
                    type="text"
                    placeholder="https://example.com/api"
                    value={cslApi}
                    onChange={(event) => setCslApi(event.target.value)}
                  />
                </Field>
              </div>
            )}

            {source !== "default" && (
              <div className="skin-row">
                <span className="skin-row__label">{t("accounts.skin.model")}</span>
                <Select
                  value={model}
                  options={[
                    { value: "wide", label: t("api.skin.model.wide") },
                    { value: "slim", label: t("api.skin.model.slim") },
                  ]}
                  ariaLabel={t("accounts.skin.model")}
                  onChange={(value) => setModel(normalizeSkinModel(value))}
                />
              </div>
            )}
          </>
        ) : canUpload ? (
          <>
            <div className="skin-row">
              <span className="skin-row__label">{t("accounts.skin.uploadPath")}</span>
              <Field>
                <input
                  type="text"
                  value={uploadPath}
                  onChange={(event) => setUploadPath(event.target.value)}
                />
              </Field>
              <Button variant="tonal" onClick={() => void pick("upload")}>
                {t("accounts.skin.pick")}
              </Button>
            </div>

            <div className="skin-row">
              <span className="skin-row__label">{t("accounts.skin.model")}</span>
              <Select
                value={uploadModel}
                options={skinModelOptions()}
                ariaLabel={t("accounts.skin.model")}
                onChange={setUploadModel}
              />
            </div>
          </>
        ) : (
          <p className="sheet__note">{t("accounts.skin.uploadUnavailable")}</p>
        )}

        {error && <p className="skin-form__error">{error}</p>}

        {offline ? (
          <div className="skin-form__actions">
            <Button
              variant="tonal"
              loading={busy}
              onClick={() =>
                void run(async () => {
                  await api.clearOfflineSkin(account.id);
                }, t("accounts.skin.applied"))
              }
            >
              {t("accounts.skin.reset")}
            </Button>
            <Button
              variant="primary"
              loading={busy}
              disabled={!canApply}
              onClick={() =>
                void run(async () => {
                  await api.setOfflineSkin(account.id, {
                    source,
                    model,
                    ...(source === "local" ? { skin_path: localPath.trim() } : {}),
                    ...(source === "custom_skin_loader_api" ? { csl_api: cslApi.trim() } : {}),
                  });
                }, t("accounts.skin.applied"))
              }
            >
              {t("accounts.skin.apply")}
            </Button>
          </div>
        ) : (
          canUpload && (
            <div className="skin-form__actions">
              <Button
                variant="primary"
                loading={busy}
                disabled={uploadPath.trim() === ""}
                onClick={() =>
                  void run(async () => {
                    await api.uploadAccountSkin(account.id, uploadPath.trim(), uploadModel);
                  }, t("accounts.skin.uploaded"))
                }
              >
                {t("accounts.skin.upload")}
              </Button>
            </div>
          )
        )}
      </div>
    </Sheet>
  );
}
