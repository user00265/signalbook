<script>
  const PROVIDERS = {
    qrz: { label: 'QRZ.com', hint: 'XML API (account required)' },
    hamqth: { label: 'HamQTH', hint: 'XML API (account required)' },
    qrzru: { label: 'QRZ.ru', hint: 'XML API (account required)' },
    callook: { label: 'Callook.info', hint: 'Keyless US FCC fallback' }
  };

  const DEFAULT_ORDER = ['qrz', 'hamqth', 'qrzru', 'callook'];

  let {
    order = $bindable([...DEFAULT_ORDER]),
    disabled = false
  } = $props();

  let draggingIndex = $state(-1);

  let items = $derived.by(() => {
    const clean = [];
    for (const key of Array.isArray(order) ? order : []) {
      const k = String(key || '').toLowerCase();
      if (PROVIDERS[k] && !clean.includes(k)) {
        clean.push(k);
      }
    }
    for (const k of DEFAULT_ORDER) {
      if (!clean.includes(k)) {
        clean.push(k);
      }
    }
    return clean;
  });

  function move(from, to) {
    if (disabled || to < 0 || to >= items.length || from === to) return;
    const next = [...items];
    const [moved] = next.splice(from, 1);
    next.splice(to, 0, moved);
    order = next;
  }

  function handleDragStart(index, event) {
    if (disabled) return;
    draggingIndex = index;
    if (event.dataTransfer) {
      event.dataTransfer.effectAllowed = 'move';
      event.dataTransfer.setData('text/plain', String(index));
    }
  }

  function handleDragOver(event) {
    if (disabled) return;
    event.preventDefault();
    if (event.dataTransfer) {
      event.dataTransfer.dropEffect = 'move';
    }
  }

  function handleDrop(targetIndex, event) {
    if (disabled) return;
    event.preventDefault();
    const from = draggingIndex;
    draggingIndex = -1;
    if (from >= 0 && from !== targetIndex) {
      move(from, targetIndex);
    }
  }
</script>

<ul class="m-0 p-0 list-none border border-border rounded-md divide-y divide-border-muted bg-surface {disabled ? 'opacity-60' : ''}">
  {#each items as key, idx (key)}
    {@const meta = PROVIDERS[key]}
    <li
      class="flex items-center justify-between gap-2 px-3 py-2 text-sm {disabled ? '' : 'cursor-grab hover:bg-subtle'}"
      draggable={!disabled}
      ondragstart={(e) => handleDragStart(idx, e)}
      ondragover={handleDragOver}
      ondrop={(e) => handleDrop(idx, e)}
      ondragend={() => (draggingIndex = -1)}
    >
      <div class="flex items-center gap-2.5 min-w-0">
        <span class="mono text-xs font-semibold text-muted w-4 text-center">{idx + 1}</span>
        <div class="min-w-0">
          <span class="font-medium text-ink block leading-tight">{meta.label}</span>
          <span class="text-xs text-muted block">{meta.hint}</span>
        </div>
      </div>
      <div class="flex items-center gap-1 shrink-0">
        <button
          type="button"
          class="btn btn-sm"
          disabled={disabled || idx === 0}
          aria-label={`Move ${meta.label} up`}
          onclick={() => move(idx, idx - 1)}
        >
          Up
        </button>
        <button
          type="button"
          class="btn btn-sm"
          disabled={disabled || idx === items.length - 1}
          aria-label={`Move ${meta.label} down`}
          onclick={() => move(idx, idx + 1)}
        >
          Down
        </button>
      </div>
    </li>
  {/each}
</ul>
