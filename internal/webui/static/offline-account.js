import {
  activeAccount,
  clearActiveAccount,
  clearOfflineAccount,
  accountVersion,
  listOfflineOutbox,
  setActiveAccount,
  storagePartition,
  deploymentPrefix,
} from "./offline-storage.js";

// i18n.js is a plain script the page also loads directly: importing it
// here keeps the module graph self-contained, and it degrades to the
// English key where there is no document.
import "./i18n.js";

// The test harness evaluates these modules without running the import,
// so the fallback has to stand on its own: it answers in English.
const t = globalThis.liseurT ?? ((key) => key);

const account = document.body?.dataset.offlineAccount;
const partition = storagePartition();
export const offlineAccountReady = account
  ? accountVersion(partition).then(async version => {
    const response = await fetch(deploymentPrefix() + "ui/offline/account", {
      cache: "no-store", credentials: "same-origin",
    });
    if (!response.ok || response.redirected) return;
    const server = await response.json();
    if (server.account === account) {
      await setActiveAccount(partition, account, version);
    } else if (await activeAccount(partition) === account) {
      // The session belongs to somebody else now. The marker must stop
      // saying this browser speaks for the account that saved books
      // here, or the shelf would offer that account's offline library
      // to the wrong reader. The data itself stays: it is theirs again
      // the moment they sign back in.
      await clearActiveAccount(partition);
    }
  })
    .catch(error => console.warn("offline account marker could not be updated", error))
  : Promise.resolve();

let signingOut = false;
document.addEventListener("submit", async event => {
  const form = event.target;
  if (!(form instanceof HTMLFormElement) || !form.action.endsWith("/logout") || signingOut)
    return;
  event.preventDefault();
  if (!account) {
    form.submit();
    return;
  }
  try {
    const pending = await listOfflineOutbox({ partition, account, state: null });
    if (pending.length && !window.confirm(t(
      "Reading changes on this device are waiting to sync. Signing out will remove them. Continue?",
    ))) return;
    signingOut = true;
    await clearOfflineAccount(partition, account);
    form.submit();
  } catch (error) {
    console.warn("offline account data could not be cleared", error);
    signingOut = false;
    window.alert(t("Offline data could not be cleared. Please try signing out again."));
  }
});
