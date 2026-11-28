<script>
  import { api, ApiError } from '../lib/api.js';
  import StatusBadge from '../lib/components/StatusBadge.svelte';

  let {
    activeLogbook = null,
    stationLocations = [],
    initialTab = 'adif',
    navigationNonce = 0
  } = $props();

  const EXPORT_FORMATS = [
    {
      id: 'adif',
      label: 'ADIF',
      detail: 'ADIF 3.1.8 standard logbook interchange file'
    },
    {
      id: 'csv',
      label: 'CSV (Spreadsheet / SOTA)',
      detail: 'Tabular export for spreadsheets or SOTA database uploads'
    },
    {
      id: 'kml',
      label: 'KML (Google Earth)',
      detail: 'Station pins and great-circle contact paths'
    },
    {
      id: 'qsl_labels',
      label: 'QSL Labels / Postcards (PDF/CSV)',
      detail: 'Printable QSL label sheets or postcard mail merge'
    },
    {
      id: 'cabrillo',
      label: 'Cabrillo',
      detail: 'Contest log format for adjudication submission'
    }
  ];

  let importTab = $state('adif'); // 'adif' | 'simplefle'
  let selectedLocationId = $state('');

  $effect(() => {
    const _n = navigationNonce;
    if (initialTab === 'adif' || initialTab === 'simplefle') {
      importTab = initialTab;
    }
  });

  // ADIF import state
  let adifFile = $state(null);
  let adifFileName = $state('');
  let adifFileSize = $state(0);

  // SimpleFLE import state
  let simpleFleText = $state('');

  // Import submission state
  let importSubmitting = $state(false);
  let importError = $state('');
  let importResult = $state(null);

  // Export form state
  let exportFormat = $state('adif');
  let csvVariant = $state('spreadsheet'); // 'spreadsheet' | 'sota'
  let qslOutputFormat = $state('pdf'); // 'pdf' | 'csv'
  let cabrilloContest = $state('');
  let cabrilloCategoryBand = $state('ALL');
  let cabrilloCategoryPower = $state('LOW');
  let cabrilloCategoryMode = $state('MIXED');
  let exportScope = $state('active'); // 'active' | 'all_personal'
  let exportStartUtc = $state('');
  let exportEndUtc = $state('');
  let exportSubmitting = $state(false);
  let exportError = $state('');
  let exportResult = $state(null);

  let activeCallsign = $derived(
    activeLogbook?.station_callsign || activeLogbook?.callsign || 'KF0ACN'
  );

  let activeLogbookName = $derived(
    activeLogbook?.name || 'General'
  );

  $effect(() => {
    const locations = Array.isArray(stationLocations) ? stationLocations : [];
    if (locations.length === 0) {
      selectedLocationId = '';
      return;
    }
    const defaultId = activeLogbook?.default_location_id;
    const hasCurrent = locations.some((loc) => String(loc.id) === String(selectedLocationId));
    if (!hasCurrent) {
      const preferred = locations.find((loc) => String(loc.id) === String(defaultId)) || locations[0];
      selectedLocationId = String(preferred.id);
    }
  });

  function formatBytes(bytes) {
    if (!bytes || bytes < 1024) return `${bytes || 0} B`;
    if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
    return `${(bytes / (1024 * 1024)).toFixed(2)} MB`;
  }

  function handleAdifFileChange(event) {
    const file = event.currentTarget.files?.[0] || null;
    adifFile = file;
    adifFileName = file ? file.name : '';
    adifFileSize = file ? file.size : 0;
    importError = '';
  }

  function toUtcIso(localDateTime) {
    if (!localDateTime) return '';
    return `${localDateTime}:00Z`;
  }

  async function handleImportSubmit(event) {
    event.preventDefault();
    importError = '';
    importResult = null;

    if (!activeLogbook?.id) {
      importError =
        importTab === 'adif'
          ? 'Select a logbook before importing an ADIF file.'
          : 'Select a logbook before importing SimpleFLE text.';
      return;
    }

    if (importTab === 'adif') {
      if (!adifFile) {
        importError = 'Choose an ADIF file (.adi or .adif) before queuing an import.';
        return;
      }
    } else if (!simpleFleText.trim()) {
      importError = 'Paste SimpleFLE log lines before importing.';
      return;
    }

    importSubmitting = true;
    try {
      if (importTab === 'adif') {
        const formData = new FormData();
        formData.append('file', adifFile);
        if (selectedLocationId) {
          formData.append('station_location_id', selectedLocationId);
        }
        const data = await api.post(
          `/logbooks/${encodeURIComponent(activeLogbook.id)}/import/adif`,
          formData
        );
        importResult = data?.job_id
          ? {
              mode: 'queued',
              status: data.status || 'pending',
              job_id: data.job_id,
              message: 'ADIF import queued for background processing.'
            }
          : {
              mode: 'sync',
              status: 'completed',
              added: data?.added ?? 0,
              merged: data?.merged ?? 0,
              skipped: data?.skipped ?? 0,
              errors: Array.isArray(data?.errors) ? data.errors : [],
              message: 'ADIF import completed.'
            };
      } else {
        const data = await api.post(
          `/logbooks/${encodeURIComponent(activeLogbook.id)}/import/simplefle`,
          {
            text: simpleFleText.trim(),
            station_location_id: selectedLocationId
          }
        );
        importResult = {
          mode: 'sync',
          status: 'completed',
          added: data?.added ?? 0,
          merged: data?.merged ?? 0,
          skipped: data?.skipped ?? 0,
          errors: Array.isArray(data?.errors) ? data.errors : [],
          message: 'SimpleFLE import completed.'
        };
      }
    } catch (err) {
      importError =
        err instanceof ApiError
          ? err.message
          : 'Could not import the file. Try again.';
    } finally {
      importSubmitting = false;
    }
  }

  function extractFilename(contentDisposition, fallback) {
    if (!contentDisposition) return fallback;
    const match = /filename\*?=(?:UTF-8''|")?([^";\n]+)"?/i.exec(contentDisposition);
    return match && match[1] ? match[1].trim() : fallback;
  }

  async function downloadExportFile(url, fallbackFilename, successMessage) {
    const res = await fetch(url, { credentials: 'same-origin' });
    if (!res.ok) {
      let message = 'Could not download the export. Try again.';
      try {
        const errBody = await res.json();
        if (errBody && typeof errBody.error === 'string' && errBody.error.trim()) {
          message = errBody.error.trim();
        }
      } catch {
        // Fall back to default message.
      }
      exportError = message;
      return;
    }

    const blob = await res.blob();
    const filename = extractFilename(
      res.headers.get('content-disposition'),
      fallbackFilename
    );
    const objectUrl = URL.createObjectURL(blob);
    const link = document.createElement('a');
    link.href = objectUrl;
    link.download = filename;
    document.body.appendChild(link);
    link.click();
    link.remove();
    URL.revokeObjectURL(objectUrl);

    exportResult = {
      status: 'Downloaded',
      message: successMessage,
      filename
    };
  }

  async function handleExportSubmit(event) {
    event.preventDefault();
    exportError = '';
    exportResult = null;

    if (exportStartUtc && exportEndUtc && exportEndUtc <= exportStartUtc) {
      exportError = 'End UTC must be later than Start UTC for a half-open range.';
      return;
    }

    exportSubmitting = true;
    try {
      if (!activeLogbook?.id) {
        exportError = 'Select a logbook before exporting.';
        return;
      }
      const params = new URLSearchParams();
      if (exportStartUtc) params.set('start', toUtcIso(exportStartUtc));
      if (exportEndUtc) params.set('end', toUtcIso(exportEndUtc));

      const base = `/api/logbooks/${encodeURIComponent(activeLogbook.id)}/export`;
      const callPrefix = activeCallsign || 'signalbook';

      if (exportFormat === 'adif') {
        const qs = params.toString();
        await downloadExportFile(
          `${base}/adif${qs ? `?${qs}` : ''}`,
          `${callPrefix}.adi`,
          'ADIF export downloaded.'
        );
        return;
      }
      if (exportFormat === 'csv') {
        const variant = csvVariant === 'sota' ? 'sota' : 'standard';
        params.set('variant', variant);
        await downloadExportFile(
          `${base}/csv?${params.toString()}`,
          variant === 'sota' ? `${callPrefix}-sota.csv` : `${callPrefix}.csv`,
          variant === 'sota' ? 'SOTA CSV export downloaded.' : 'CSV export downloaded.'
        );
        return;
      }
      if (exportFormat === 'kml') {
        const qs = params.toString();
        await downloadExportFile(
          `${base}/kml${qs ? `?${qs}` : ''}`,
          `${callPrefix}.kml`,
          'KML export downloaded.'
        );
        return;
      }
      if (exportFormat === 'qsl_labels') {
        const fmt = qslOutputFormat === 'csv' ? 'csv' : 'pdf';
        params.set('format', fmt);
        await downloadExportFile(
          `${base}/qsl-labels?${params.toString()}`,
          `signalbook-qsl-labels.${fmt}`,
          fmt === 'csv'
            ? 'QSL labels CSV export downloaded.'
            : 'QSL labels PDF export downloaded.'
        );
        return;
      }
      if (exportFormat === 'cabrillo') {
        if (cabrilloContest.trim()) params.set('contest', cabrilloContest.trim().toUpperCase());
        if (cabrilloCategoryBand) params.set('category_band', cabrilloCategoryBand);
        if (cabrilloCategoryPower) params.set('category_power', cabrilloCategoryPower);
        if (cabrilloCategoryMode) params.set('category_mode', cabrilloCategoryMode);
        const qs = params.toString();
        await downloadExportFile(
          `${base}/cabrillo${qs ? `?${qs}` : ''}`,
          `${callPrefix}.cbr`,
          'Cabrillo 3.0 log downloaded.'
        );
        return;
      }
    } catch (err) {
      exportError =
        err instanceof ApiError
          ? err.message
          : 'Could not prepare the export. Try again.';
    } finally {
      exportSubmitting = false;
    }
  }
</script>

<div class="io-grid">
  <section class="card" aria-labelledby="import-heading">
    <div class="card-header">
      <div>
        <h2 id="import-heading" class="card-title">Import contacts</h2>
        <p class="card-subtitle">
          Queue ADIF or SimpleFLE logs through the background worker.
        </p>
      </div>
      <StatusBadge variant="confirmed" label={activeCallsign} />
    </div>

    <div class="tabs io-tabs" role="tablist" aria-label="Import format">
      <button
        type="button"
        role="tab"
        id="tab-import-adif"
        aria-selected={importTab === 'adif'}
        aria-controls="panel-import-adif"
        class="tab-btn"
        onclick={() => {
          importTab = 'adif';
          importError = '';
        }}
      >
        ADIF import
      </button>
      <button
        type="button"
        role="tab"
        id="tab-import-simplefle"
        aria-selected={importTab === 'simplefle'}
        aria-controls="panel-import-simplefle"
        class="tab-btn"
        onclick={() => {
          importTab = 'simplefle';
          importError = '';
        }}
      >
        SimpleFLE import
      </button>
    </div>

    <form class="card-body form-grid" onsubmit={handleImportSubmit} novalidate>
      <div class="form-row">
        <div class="field">
          <label for="import-target-logbook">Target logbook</label>
          <input
            id="import-target-logbook"
            type="text"
            class="input"
            value={`${activeLogbookName} (${activeCallsign})`}
            readonly
          />
        </div>

        <div class="field">
          <label for="import-station-location">Station location snapshot</label>
          <select
            id="import-station-location"
            class="select"
            bind:value={selectedLocationId}
            disabled={!stationLocations || stationLocations.length === 0}
          >
            {#if !stationLocations || stationLocations.length === 0}
              <option value="">No station locations configured</option>
            {:else}
              {#each stationLocations as loc}
                {@const locGrid = loc.gridsquare || loc.my_gridsquare}
                <option value={String(loc.id)}>
                  {loc.name}{locGrid ? ` (${locGrid})` : ''}
                </option>
              {/each}
            {/if}
          </select>
          <span class="field-hint">
            Imported QSOs snapshot the station location fields at import time.
          </span>
        </div>
      </div>

      {#if importTab === 'adif'}
        <div
          id="panel-import-adif"
          role="tabpanel"
          aria-labelledby="tab-import-adif"
          class="form-grid"
        >
          <div class="field">
            <label for="adif-file-input">ADIF file</label>
            <input
              id="adif-file-input"
              type="file"
              class="input file-input"
              accept=".adi,.adif,.ADI,.ADIF"
              onchange={handleAdifFileChange}
            />
            {#if adifFileName}
              <span class="field-hint">
                Selected <span class="mono">{adifFileName}</span> ({formatBytes(adifFileSize)})
              </span>
            {:else}
              <span class="field-hint">
                Accepts ADIF 3.1.8 files (<span class="mono">.adi</span> or <span class="mono">.adif</span>).
              </span>
            {/if}
          </div>

          <div class="alert alert-info" role="note">
            <div>
              <strong>Deduplication policy (±15 minutes)</strong>
              <p class="notice-copy">
                Contacts match on callsign, band, normalized mode, station callsign, and satellite
                fields within ±15 minutes. Matching records merge empty fields and QSL confirmations
                only. Never overwrites fields you entered.
              </p>
            </div>
          </div>
        </div>
      {:else}
        <div
          id="panel-import-simplefle"
          role="tabpanel"
          aria-labelledby="tab-import-simplefle"
          class="form-grid"
        >
          <div class="field">
            <label for="simplefle-input">Fast Log Entry text</label>
            <textarea
              id="simplefle-input"
              class="textarea mono simplefle-area"
              rows="9"
              bind:value={simpleFleText}
              placeholder={`mycall ${activeCallsign}\nmygrid EN34\ndate 2026-11-28\n20m cw\n1412 DL1ABC 599 579\n1418 VE3VIG 599 599 # POTA US-2485`}
            ></textarea>
            <span class="field-hint">
              Paste portable POTA or SOTA notes in SimpleFLE syntax. Timestamps are interpreted as UTC.
            </span>
          </div>
        </div>
      {/if}

      {#if importError}
        <div class="alert alert-error" role="alert">
          <span>{importError}</span>
        </div>
      {/if}

      {#if importResult}
        <div class="alert alert-info" role="status" aria-live="polite">
          <div class="result-stack">
            <div class="result-head">
              <StatusBadge
                variant={importResult.mode === 'sync' ? 'confirmed' : 'queued'}
                label={importResult.status || 'Queued'}
              />
              <strong>{importResult.message || 'Import queued'}</strong>
            </div>
            <div class="result-metrics">
              {#if importResult.job_id}
                <span>Job ID <code class="mono">{importResult.job_id}</code></span>
              {/if}
              {#if importResult.mode !== 'queued'}
                <span>Added <strong class="mono">{importResult.added ?? 0}</strong></span>
                <span>Merged <strong class="mono">{importResult.merged ?? 0}</strong></span>
                <span>Skipped <strong class="mono">{importResult.skipped ?? 0}</strong></span>
              {/if}
            </div>
            {#if Array.isArray(importResult.errors) && importResult.errors.length > 0}
              <p class="notice-copy">
                {importResult.errors.length} record{importResult.errors.length === 1 ? '' : 's'} reported errors: {importResult.errors[0]}
              </p>
            {/if}
          </div>
        </div>
      {/if}

      <div class="form-actions">
        <button type="submit" class="btn btn-primary" disabled={importSubmitting}>
          {#if importSubmitting}
            Queuing import...
          {:else if importTab === 'adif'}
            Queue ADIF import
          {:else}
            Queue SimpleFLE import
          {/if}
        </button>
      </div>
    </form>
  </section>

  <section class="card" aria-labelledby="export-heading">
    <div class="card-header">
      <div>
        <h2 id="export-heading" class="card-title">Export contacts</h2>
        <p class="card-subtitle">
          Generate ADIF, CSV, KML, QSL print batches, or Cabrillo files.
        </p>
      </div>
    </div>

    <form class="card-body form-grid" onsubmit={handleExportSubmit} novalidate>
      <fieldset class="format-fieldset">
        <legend class="fieldset-legend">Export format</legend>
        <div class="format-list">
          {#each EXPORT_FORMATS as fmt}
            <label
              class="format-option"
              class:selected={exportFormat === fmt.id}
            >
              <input
                type="radio"
                name="export-format"
                value={fmt.id}
                bind:group={exportFormat}
              />
              <span class="format-copy">
                <span class="format-title">{fmt.label}</span>
                <span class="format-detail">{fmt.detail}</span>
              </span>
            </label>
          {/each}
        </div>
      </fieldset>

      {#if exportFormat === 'csv'}
        <div class="field">
          <label for="csv-variant">CSV layout</label>
          <select id="csv-variant" class="select" bind:value={csvVariant}>
            <option value="spreadsheet">Spreadsheet CSV (all core columns)</option>
            <option value="sota">SOTA CSV (summit activator / chaser format)</option>
          </select>
        </div>
      {:else if exportFormat === 'qsl_labels'}
        <div class="field">
          <label for="qsl-output-format">Label and postcard output</label>
          <select id="qsl-output-format" class="select" bind:value={qslOutputFormat}>
            <option value="pdf">PDF printable label sheet</option>
            <option value="csv">CSV mail-merge export</option>
          </select>
        </div>
      {:else if exportFormat === 'cabrillo'}
        <div class="form-row">
          <div class="field">
            <label for="cabrillo-contest">Contest identifier</label>
            <input
              id="cabrillo-contest"
              type="text"
              class="input mono"
              bind:value={cabrilloContest}
              placeholder="CQ-WW-CW"
            />
          </div>
          <div class="field">
            <label for="cabrillo-band">Category band</label>
            <select id="cabrillo-band" class="select mono" bind:value={cabrilloCategoryBand}>
              <option value="ALL">ALL</option>
              <option value="160M">160M</option>
              <option value="80M">80M</option>
              <option value="40M">40M</option>
              <option value="20M">20M</option>
              <option value="15M">15M</option>
              <option value="10M">10M</option>
              <option value="6M">6M</option>
              <option value="2M">2M</option>
            </select>
          </div>
        </div>
        <div class="form-row">
          <div class="field">
            <label for="cabrillo-power">Category power</label>
            <select id="cabrillo-power" class="select mono" bind:value={cabrilloCategoryPower}>
              <option value="HIGH">HIGH</option>
              <option value="LOW">LOW</option>
              <option value="QRP">QRP</option>
            </select>
          </div>
          <div class="field">
            <label for="cabrillo-mode">Category mode</label>
            <select id="cabrillo-mode" class="select mono" bind:value={cabrilloCategoryMode}>
              <option value="MIXED">MIXED</option>
              <option value="CW">CW</option>
              <option value="SSB">SSB</option>
              <option value="RTTY">RTTY</option>
              <option value="DIGI">DIGI</option>
              <option value="FM">FM</option>
            </select>
          </div>
        </div>
      {/if}

      <div class="field">
        <label for="export-logbook-scope">Logbook filter</label>
        <select id="export-logbook-scope" class="select" bind:value={exportScope}>
          <option value="active">Active logbook ({activeLogbookName} — {activeCallsign})</option>
          <option value="all_personal">All personal logbooks (excludes club stations)</option>
        </select>
      </div>

      <div class="form-row">
        <div class="field">
          <label for="export-start-utc">Start time (UTC, inclusive)</label>
          <input
            id="export-start-utc"
            type="datetime-local"
            class="input mono"
            bind:value={exportStartUtc}
          />
        </div>

        <div class="field">
          <label for="export-end-utc">End time (UTC, exclusive)</label>
          <input
            id="export-end-utc"
            type="datetime-local"
            class="input mono"
            bind:value={exportEndUtc}
          />
        </div>
      </div>
      <p class="field-hint">
        Date ranges use half-open UTC bounds: Start is included and End is excluded. Leave both blank to export all matching contacts.
      </p>

      {#if exportError}
        <div class="alert alert-error" role="alert">
          <span>{exportError}</span>
        </div>
      {/if}

      {#if exportResult}
        <div class="alert alert-info" role="status" aria-live="polite">
          <div class="result-stack">
            <div class="result-head">
              <StatusBadge variant="confirmed" label={exportResult.status || 'Ready'} />
              <strong>{exportResult.message || 'Export prepared'}</strong>
            </div>
            <div class="result-metrics">
              {#if exportResult.filename}
                <span>File <code class="mono">{exportResult.filename}</code></span>
              {/if}
              {#if exportResult.record_count !== undefined}
                <span>Records <strong class="mono">{exportResult.record_count}</strong></span>
              {/if}
              {#if exportResult.job_id}
                <span>Job ID <code class="mono">{exportResult.job_id}</code></span>
              {/if}
            </div>
          </div>
        </div>
      {/if}

      <div class="form-actions">
        <button type="submit" class="btn btn-primary" disabled={exportSubmitting}>
          {exportSubmitting ? 'Preparing export...' : 'Prepare export'}
        </button>
      </div>
    </form>
  </section>
</div>

<style>
  .io-grid {
    display: grid;
    grid-template-columns: minmax(0, 1.15fr) minmax(0, 1fr);
    gap: var(--space-5);
    align-items: start;
  }

  .io-tabs {
    padding: 0 var(--space-5);
  }

  .file-input {
    padding: 0.375rem 0.5rem;
  }

  .simplefle-area {
    min-height: 196px;
    line-height: 1.5;
  }

  .notice-copy {
    margin-top: 0.25rem;
    color: var(--text-secondary);
    line-height: 1.45;
  }

  .format-fieldset {
    border: 0;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
  }

  .fieldset-legend {
    font-size: 0.875rem;
    font-weight: 500;
    color: var(--text-primary);
    margin-bottom: var(--space-1);
    padding: 0;
  }

  .format-list {
    display: grid;
    gap: var(--space-2);
  }

  .format-option {
    display: flex;
    align-items: flex-start;
    gap: var(--space-3);
    padding: var(--space-3);
    border: 1px solid var(--border-default);
    border-radius: var(--radius-md);
    background-color: var(--bg-surface);
    cursor: pointer;
    transition: border-color var(--transition-fast), background-color var(--transition-fast);
  }

  .format-option:hover {
    background-color: var(--bg-subtle);
  }

  .format-option.selected {
    border-color: var(--accent);
    background-color: var(--status-confirmed-bg);
  }

  .format-option input {
    margin-top: 0.2rem;
    accent-color: var(--accent);
  }

  .format-copy {
    display: flex;
    flex-direction: column;
    gap: 0.125rem;
  }

  .format-title {
    font-size: 0.875rem;
    font-weight: 600;
    color: var(--text-primary);
  }

  .format-detail {
    font-size: 0.8125rem;
    color: var(--text-secondary);
  }

  .result-stack {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
    width: 100%;
  }

  .result-head {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2);
  }

  .result-metrics {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-3);
    font-size: 0.8125rem;
    color: var(--text-secondary);
  }

  .form-actions {
    display: flex;
    justify-content: flex-end;
    gap: var(--space-2);
    padding-top: var(--space-1);
  }

  @media (max-width: 980px) {
    .io-grid {
      grid-template-columns: 1fr;
    }
  }
</style>
