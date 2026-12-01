<script module>
  let nextAwardInputId = 0;
</script>

<script>
  import { onDestroy } from 'svelte';
  import { lookupAwardRefs } from '../refdata.js';

  const DEBOUNCE_MS = 180;

  let {
    id = '',
    name = '',
    program = '',
    value = $bindable(''),
    placeholder = '',
    disabled = false,
    className = '',
    oninput = null
  } = $props();

  const fallbackId = `award-ref-${++nextAwardInputId}`;
  const datalistId = $derived(`${id || fallbackId}-list`);

  let suggestions = $state([]);
  let timer = null;
  let abortController = null;
  let requestSeq = 0;

  function cancelPending() {
    if (timer !== null) {
      clearTimeout(timer);
      timer = null;
    }
    if (abortController) {
      abortController.abort();
      abortController = null;
    }
  }

  function handleInput(event) {
    if (typeof oninput === 'function') {
      oninput(event);
    }

    cancelPending();

    const query = String(event.currentTarget?.value ?? value ?? '').trim();
    if (!program || query.length < 1) {
      suggestions = [];
      return;
    }

    const activeProgram = program;
    const seq = ++requestSeq;
    timer = setTimeout(async () => {
      timer = null;
      const controller = new AbortController();
      abortController = controller;
      const results = await lookupAwardRefs(activeProgram, query, {
        signal: controller.signal
      });
      if (seq === requestSeq && !controller.signal.aborted) {
        suggestions = results;
      }
    }, DEBOUNCE_MS);
  }

  onDestroy(() => {
    cancelPending();
  });
</script>

<input
  id={id || undefined}
  name={name || undefined}
  type="text"
  class="input mono uppercase {className}"
  list={datalistId}
  bind:value
  {placeholder}
  {disabled}
  oninput={handleInput}
  autocomplete="off"
/>
<datalist id={datalistId}>
  {#each suggestions as item (item.code)}
    <option value={item.code}>{item.name || item.code}{item.country ? ` (${item.country})` : ''}</option>
  {/each}
</datalist>
