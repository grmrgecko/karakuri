<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';

  let { connectionId }: { connectionId: string } = $props();

  interface Pin {
    title: string;
    icon: string;
    require_admin: boolean;
    show_in_sidebar: boolean;
    new_tab: boolean;
    below_settings: boolean;
  }

  interface Status {
    pin: Pin | null;
    frame_origins: string[];
    assist_features: string[];
    pin_error?: string;
    pin_warning?: string;
  }

  let title = $state('Karakuri Flows');
  // FLOW_ICON shows nodes joined by wires. KURI_ICON is Kuri, Karakuri's
  // mascot, which Home Assistant can draw only with Karakuri Assist installed.
  const FLOW_ICON = 'mdi:transit-detour';
  const KURI_ICON = 'karakuri:kuri';
  let icon = $state(FLOW_ICON);
  let requireAdmin = $state(true);
  let newTab = $state(false);
  let belowSettings = $state(false);
  let assistFeatures = $state<string[]>([]);
  let pinned = $state(false);
  let origins = $state<string[]>([]);
  let pinError = $state('');
  let pinWarning = $state('');
  let loaded = $state(false);
  let busy = $state(true);
  let error = $state('');
  let message = $state('');
  let canBelowSettings = $derived(assistFeatures.includes('sidebar_bottom'));
  let canOpenNewTab = $derived(assistFeatures.includes('sidebar_new_tab'));
  let path = $derived(`/connections/${connectionId}/home-assistant/flows-pin`);

  function errorText(cause: unknown) {
    return (cause as { message?: string })?.message || 'Home Assistant could not be reached.';
  }

  async function load() {
    busy = true;
    error = '';
    try {
      const status = await api.get<Status>(path);
      origins = status.frame_origins;
      assistFeatures = status.assist_features;
      pinError = status.pin_error || '';
      pinWarning = status.pin_warning || '';
      // A new pin takes every Karakuri Assist option the installed version offers.
      if (!status.pin) {
        if (status.assist_features.includes('icon_kuri')) icon = KURI_ICON;
        newTab = status.assist_features.includes('sidebar_new_tab');
        belowSettings = status.assist_features.includes('sidebar_bottom');
      } else {
        title = status.pin.title;
        icon = status.pin.icon;
        requireAdmin = status.pin.require_admin;
        newTab = status.pin.new_tab;
        belowSettings = status.pin.below_settings;
        pinned = status.pin.show_in_sidebar;
      }
      loaded = true;
    } catch (cause) {
      error = errorText(cause);
    } finally {
      busy = false;
    }
  }

  onMount(load);

  async function save() {
    busy = true;
    error = '';
    message = '';
    try {
      const pin = await api.put<Pin>(path, {
        title,
        icon,
        require_admin: requireAdmin,
        new_tab: newTab && canOpenNewTab,
        below_settings: belowSettings && canBelowSettings,
      });
      message = pinned ? 'Sidebar entry updated.' : 'Flows pinned to Home Assistant.';
      pinned = pin.show_in_sidebar;
      newTab = pin.new_tab;
      belowSettings = pin.below_settings;
    } catch (cause) {
      error = errorText(cause);
    } finally {
      busy = false;
    }
  }

  async function unpin() {
    busy = true;
    error = '';
    message = '';
    try {
      await api.delete(path);
      pinned = false;
      message = 'Removed from the Home Assistant sidebar.';
    } catch (cause) {
      error = errorText(cause);
    } finally {
      busy = false;
    }
  }
</script>

<section class="flows-pin text-sm">
  <div class="font-medium mb-1">Home Assistant sidebar</div>
  <p class="text-xs opacity-70 mb-2">
    Show Karakuri's Flows page in Home Assistant's sidebar. People sign in to Karakuri inside the page the first time.
  </p>
  {#if pinError}
    <p class="pin-warning mb-2" role="note"><i class="la la-exclamation-triangle"></i> Pinning is unavailable: {pinError}</p>
  {:else if pinWarning}
    <p class="pin-warning mb-2" role="note"><i class="la la-exclamation-triangle"></i> {pinWarning}</p>
  {/if}
  {#if loaded}
    <div class="grid sm:grid-cols-2 gap-3 mb-2">
      <label>
        <span class="block text-xs mb-1">Sidebar title</span>
        <input class="input w-full" bind:value={title} maxlength="120" disabled={busy} />
      </label>
      <label>
        <span class="block text-xs mb-1">Sidebar icon</span>
        <input class="input w-full" bind:value={icon} list="home-assistant-flows-icons" maxlength="80" pattern="(mdi|karakuri):[a-z0-9]+(-[a-z0-9]+)*" disabled={busy} />
        <datalist id="home-assistant-flows-icons">
          <option value={FLOW_ICON}></option>
          {#if assistFeatures.includes('icon_kuri')}<option value={KURI_ICON}></option>{/if}
        </datalist>
      </label>
    </div>
    <label class="flex items-center gap-2 mb-2">
      <input type="checkbox" bind:checked={requireAdmin} disabled={busy} />
      Visible only to Home Assistant administrators
    </label>
    {#if canBelowSettings}
      <label class="flex items-start gap-2 mb-2">
        <input type="checkbox" class="mt-1" bind:checked={belowSettings} disabled={busy} />
        <span>
          Show below Settings
          <span class="block text-xs opacity-70">Custom Sidebar's arrangement takes precedence when it is installed.</span>
        </span>
      </label>
    {/if}
    {#if canOpenNewTab}
      <label class="flex items-start gap-2 mb-2">
        <input type="checkbox" class="mt-1" bind:checked={newTab} disabled={busy} />
        <span>
          Open in a new tab
          <span class="block text-xs opacity-70">Karakuri opens in its own tab instead of inside Home Assistant.</span>
        </span>
      </label>
    {/if}
    {#if !canBelowSettings && !canOpenNewTab}
      <p class="text-xs opacity-70 mb-2">
        Install the Karakuri Assist integration in Home Assistant to show this entry below Settings or open it in a new tab.
      </p>
    {/if}
    <div class="flex flex-wrap gap-2 mb-2">
      <button type="button" class="btn btn-secondary" disabled={busy || !!pinError || !title.trim()} onclick={save}>
        {pinned ? 'Update sidebar entry' : 'Pin Flows to Home Assistant'}
      </button>
      {#if pinned}
        <button type="button" class="btn btn-secondary" disabled={busy} onclick={unpin}>Unpin</button>
      {/if}
    </div>
    <p class="text-xs opacity-70">
      {#if origins.length > 0}
        Pages may be framed by {origins.join(', ')}.
      {:else}
        No Home Assistant address is known yet, so no page may frame Karakuri.
      {/if}
    </p>
  {:else if !busy}
    <button type="button" class="btn btn-secondary mb-2" onclick={load}>Retry</button>
  {/if}
  {#if busy}<p class="text-xs" role="status">Waiting for Home Assistant…</p>{/if}
  {#if error}<p class="text-xs" role="alert">{error}</p>{/if}
  {#if message}<p class="text-xs" role="status">{message}</p>{/if}
</section>

<style>
  .flows-pin {
    border-top: 1px solid var(--theme-surface1, rgba(127, 127, 127, 0.3));
    padding-top: 0.75rem;
  }

  .pin-warning {
    color: var(--theme-warning, #f9e2af);
  }
</style>
