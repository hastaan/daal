import daalFlatUrl from '@branding/sources/daal-eagle.svg?url';
import daalHeroUrl from '@branding/sources/daal-eagle-transparent.png';
import { CATALOG, REPO_URL, RELEASE_PAGE_URL, downloadUrl, formatBytes, type DownloadFile } from './downloads';

export function App() {
  return (
    <div>
      <header className="shell">
        <div className="nav">
          <div className="nav-brand">
            <img src={daalFlatUrl} alt="" aria-hidden />
            <span>Daal</span>
          </div>
          <nav className="nav-links">
            {CATALOG.files.length > 0 && <a href="#downloads">Downloads</a>}
            <a href={REPO_URL} rel="noopener noreferrer">
              Source
            </a>
          </nav>
        </div>
      </header>

      <main className="shell">
        <section className="hero">
          <div>
            <p className="tag">Censorship circumvention for Android.</p>
            <h1>
              Reach the open web from <span className="accent">networks that block it</span>.
            </h1>
            <p className="lede">No analytics, no accounts.</p>
          </div>
          <div className="hero-art">
            <img src={daalHeroUrl} alt="" aria-hidden />
          </div>
        </section>

        <section id="downloads" className="downloads-section">
          <div className="section-head">
            <h2>Downloads</h2>
            {CATALOG.tag && (
              <span className="version">
                <a href={RELEASE_PAGE_URL} rel="noopener noreferrer">
                  <strong>{CATALOG.tag}</strong>
                </a>
              </span>
            )}
          </div>
          {CATALOG.files.length === 0 ? (
            <p style={{ color: 'var(--muted)', fontSize: '14px', margin: '0 0 8px' }}>
              No downloads here. Get Daal from the person who told you about it.
            </p>
          ) : (
            <div className="download-list">
              {CATALOG.files.map((f) => (
                <DownloadRow key={f.name} file={f} />
              ))}
            </div>
          )}
        </section>
      </main>

      <footer className="shell">
        <div className="foot">
          <div>Daal · GPL-3.0-or-later · No telemetry.</div>
          <div style={{ display: 'flex', gap: '20px' }}>
            <a href={REPO_URL} rel="noopener noreferrer">
              Source
            </a>
          </div>
        </div>
      </footer>
    </div>
  );
}

function DownloadRow({ file }: { file: DownloadFile }) {
  return (
    <a className="download-item" href={downloadUrl(file)} download={file.name} rel="noopener noreferrer">
      <div>
        <div className="name">{file.name}</div>
        <div style={{ color: 'var(--muted)', fontSize: 12 }}>{file.label}</div>
        <div style={{ color: 'var(--dim)', fontSize: 11, wordBreak: 'break-all' }}>SHA-256 {file.sha256}</div>
      </div>
      <span className="meta">{formatBytes(file.bytes)}</span>
    </a>
  );
}
