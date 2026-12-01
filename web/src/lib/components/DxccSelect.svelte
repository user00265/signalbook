<script>
  import { onMount } from 'svelte';
  import { loadDxccEntities } from '../refdata.js';

  let {
    id = '',
    name = '',
    value = $bindable(''),
    required = false,
    disabled = false,
    allowEmpty = true,
    emptyLabel = 'Select DXCC entity',
    className = '',
    onchange = null
  } = $props();

  let entities = $state([]);

  const normalizedValue = $derived(
    value === null || value === undefined ? '' : String(value).trim()
  );

  const hasMissingValue = $derived(
    normalizedValue !== '' &&
      /^\d+$/.test(normalizedValue) &&
      Number(normalizedValue) > 0 &&
      !entities.some((ent) => String(ent.adif) === normalizedValue)
  );

  onMount(() => {
    let cancelled = false;
    loadDxccEntities().then((items) => {
      if (!cancelled) {
        entities = items;
      }
    });
    return () => {
      cancelled = true;
    };
  });

  function handleChange(event) {
    if (typeof onchange === 'function') {
      onchange(event);
    }
  }
</script>

<select
  id={id || undefined}
  name={name || undefined}
  class="select {className}"
  bind:value
  {required}
  {disabled}
  onchange={handleChange}
>
  {#if allowEmpty}
    <option value="">{emptyLabel}</option>
  {/if}
  {#if hasMissingValue}
    <option value={normalizedValue}>DXCC #{normalizedValue}</option>
  {/if}
  {#each entities as ent (ent.adif)}
    <option value={String(ent.adif)}>{ent.name} ({ent.adif})</option>
  {/each}
</select>
