<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';

  let { id, dashboardName }: { id: string; dashboardName: string } = $props();

  interface Target {
    id: string;
    name: string;
  }

  interface Pin {
    title: string;
    icon: string;
    require_admin: boolean;
    show_in_sidebar: boolean;
    allow_operate: boolean;
  }

  const icons = [
    'mdi:view-dashboard', 'mdi:home', 'mdi:lightbulb', 'mdi:thermometer',
    'mdi:flash', 'mdi:cctv', 'mdi:music', 'mdi:weather-partly-cloudy',
  ];

  let targets = $state<Target[]>([]);
  let selected = $state('');
  let title = $state('');
  let icon = $state(icons[0]);
  let requireAdmin = $state(false);
  let allowOperate = $state(false);
  let pinned = $state(false);
  let busy = $state(true);
  let loaded = $state(false);
  let pinError = $state('');
  let pinWarning = $state('');
  let error = $state('');
  let message = $state('');
  let base = $derived(`/dashboards/${id}/home-assistant`);
  let pinPath = $derived(`${base}/${selected}`);

  function errorText(cause: unknown) {
    return (cause as { message?: string })?.message || 'Home Assistant could not be reached.';
  }

  async function loadPin() {
    busy = true;
    loaded = false;
    error = '';
    message = '';
    try {
      const pin = await api.get<Pin | null>(pinPath);
      title = pin?.title || dashboardName;
      icon = pin?.icon || icons[0];
      requireAdmin = pin?.require_admin ?? false;
      allowOperate = pin?.allow_operate ?? false;
      pinned = pin?.show_in_sidebar ?? false;
      loaded = true;
    } catch (cause) {
      error = errorText(cause);
    } finally {
      busy = false;
    }
  }

  onMount(async () => {
    try {
      const options = await api.get<{ connections: Target[]; pin_error?: string; pin_warning?: string }>(base);
      targets = options.connections;
      pinError = options.pin_error || '';
      pinWarning = options.pin_warning || '';
      if (targets.length === 1) {
        selected = targets[0].id;
        await loadPin();
      }
    } catch (cause) {
      error = errorText(cause);
    } finally {
      busy = false;
    }
  });

  async function savePin() {
    busy = true;
    error = '';
    message = '';
    try {
      const pin = await api.put<Pin>(pinPath, { title, icon, require_admin: requireAdmin, allow_operate: allowOperate });
      message = pinned ? 'Sidebar entry updated.' : 'Pinned to Home Assistant.';
      title = pin.title;
      icon = pin.icon;
      pinned = pin.show_in_sidebar;
      allowOperate = pin.allow_operate;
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
      await api.delete(pinPath);
      pinned = false;
      message = 'Removed from the Home Assistant sidebar.';
    } catch (cause) {
      error = errorText(cause);
    } finally {
      busy = false;
    }
  }
</script>

{#if pinError}
  <p class="pin-warning text-sm mb-3" role="note"><i class="la la-exclamation-triangle"></i> Pinning is unavailable: {pinError}</p>
{:else if pinWarning}
  <p class="pin-warning text-sm mb-3" role="note"><i class="la la-exclamation-triangle"></i> {pinWarning}</p>
{/if}
{#if targets.length > 0}
  <label class="block mb-3">
    <span class="block text-sm mb-1">Home Assistant connection</span>
    <select class="input w-full" bind:value={selected} disabled={busy} onchange={() => selected && loadPin()}>
      <option value="" disabled>Select a connection</option>
      {#each targets as target (target.id)}
        <option value={target.id}>{target.name}</option>
      {/each}
    </select>
  </label>
{:else if !busy && !error}
  <p class="text-sm mb-2">Add a Home Assistant connection with administrator credentials to pin dashboards here.</p>
{/if}
{#if loaded}
  <form class="grid gap-3 mb-2" onsubmit={(event) => { event.preventDefault(); void savePin(); }}>
    <div class="grid sm:grid-cols-2 gap-3">
      <label>
        <span class="block text-sm mb-1">Sidebar title</span>
        <input class="input w-full" bind:value={title} required maxlength="120" disabled={busy} />
      </label>
      <label>
        <span class="block text-sm mb-1">Sidebar icon</span>
        <input class="input w-full" bind:value={icon} list="home-assistant-pin-icons" required maxlength="80" pattern="mdi:[a-z0-9]+(-[a-z0-9]+)*" disabled={busy} />
        <datalist id="home-assistant-pin-icons">
          {#each icons as item (item)}
            <option value={item}></option>
          {/each}
        </datalist>
      </label>
    </div>
    <label class="flex items-center gap-2 text-sm">
      <input type="checkbox" bind:checked={requireAdmin} disabled={busy} />
      Visible only to Home Assistant administrators
    </label>
    <label class="flex items-start gap-2 text-sm">
      <input type="checkbox" class="mt-1" bind:checked={allowOperate} disabled={busy} />
      <span>
        Let people operate controls from Home Assistant
        <span class="block text-xs text-text-muted">
          Presses act as you. Anyone who can open the pin can copy its address, so leave this off unless the pin should control the house.
        </span>
      </span>
    </label>
    <div class="flex flex-wrap gap-2">
      <button class="btn btn-primary" disabled={busy || !!pinError}>{pinned ? 'Update pin' : 'Pin to Home Assistant'}</button>
      {#if pinned}
        <button class="btn btn-secondary" type="button" disabled={busy} onclick={unpin}>Unpin</button>
      {/if}
    </div>
  </form>
{:else if selected && !busy}
  <button class="btn btn-secondary mb-2" onclick={loadPin}>Retry</button>
{/if}
{#if busy}<p class="text-sm" role="status">Waiting for Home Assistant…</p>{/if}
{#if error}<p class="text-sm mb-2" role="alert">{error}</p>{/if}
{#if message}<p class="text-sm mb-2" role="status">{message}</p>{/if}

<style>
  .pin-warning {
    color: var(--theme-warning, #f9e2af);
  }
</style>
