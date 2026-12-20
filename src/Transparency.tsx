// What Crew Link reads, what it shares, and what it never touches — shown before anyone downloads the app.

const SOURCE = 'https://github.com/SCDA-DS/crew-link';

const ROWS: { what: string; detail: string; shared: 'always' | 'on' | 'off' | 'never' | 'private' }[] = [
  { what: 'Your in-game name', detail: 'So your crew knows whose card it is.', shared: 'always' },
  { what: 'Vitals', detail: 'Health, heart rate, oxygen, body temperature, food and water.', shared: 'on' },
  { what: 'Status', detail: 'Alive, downed or dead; "Need medic"; on foot or seated; crew role and seat. Also spawn / downed / death events.', shared: 'on' },
  { what: 'Location', detail: 'System, planet or moon, station or zone; armistice zone. On 4.10: the jurisdiction you last entered (from Game.log).', shared: 'on' },
  { what: 'Ship', detail: 'Ship name; landed or flying, speed, altitude, fuel; warning lights (taking hits, missile lock…). From 5.0: hull, shields, quantum travel and destination.', shared: 'on' },
  { what: 'Environment', detail: 'Outside temperature, radiation, breathable air.', shared: 'off' },
  { what: 'Tracked contract', detail: 'Title and current objective.', shared: 'off' },
  { what: 'CrimeStat', detail: 'Your CrimeStat level.', shared: 'off' },
  { what: 'Shard', detail: "The server you're on, so your org can see who's on the same one (needs Game Telemetry Debug Info in game).", shared: 'on' },
  { what: 'Contract log', detail: 'Contracts you accept, complete or fail, "Awarded … aUEC" payouts and blueprints received (from Game.log). Goes to your own log in Cargo Manifest and ticks blueprints off in Crafting. Optional button to import your old game logs too.', shared: 'private' },
  { what: 'aUEC balance', detail: "The game's feed includes it. Crew Link reads past it and never sends it.", shared: 'never' },
  { what: 'Game telemetry passphrase (5.0+)', detail: 'You paste it into the app once. It stays in the app\'s settings on your PC and is only given to the game on your PC.', shared: 'never' },
];

const LABEL = { private: 'Only you — switch it off any time', always: 'Always, while linked', on: 'Shared — you can switch it off', off: 'Off — only if you switch it on', never: 'Never sent' };

export function Transparency() {
  return (
    <section className="cl-panel cl-trust" aria-label="What Crew Link reads and shares">
      <h2>What Crew Link reads and shares</h2>
      <p>
        Crew Link reads <b>Star Citizen's own telemetry feed</b> — a data stream the game itself offers on your PC (127.0.0.1) once you
        switch it on. From <b>Game.log</b> it reads only: your handle, the jurisdiction you last entered and armistice on/off (4.10's
        feed has no name or location), plus contract results, payouts and blueprints received for your private contract log —
        every other line is ignored. It does <b>not</b> read
        game memory, inject anything, read other files, log keys or touch chat.
      </p>
      <div className="cl-scroll">
        <table className="cl-table">
          <thead><tr><th>Data</th><th>What it is</th><th>Shared with your org?</th></tr></thead>
          <tbody>
            {ROWS.map((r) => (
              <tr key={r.what}>
                <th scope="row">{r.what}</th>
                <td>{r.detail}</td>
                <td><span className={`cl-share ${r.shared}`}>{LABEL[r.shared]}</span></td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <h3>Who sees it</h3>
      <ul>
        <li>Only members of the <b>one org you choose</b> when you link your PC (or nobody). You can change it or unlink any time on this page.</li>
        <li>Statuses disappear from the screen when you close the game, pause, or quit the app. Events (downed, died, medic calls) are kept for <b>2 days</b>, then deleted.</li>
        <li>Your Discord login never goes into the app. It gets its own random key, which you approve once here; only a scrambled (SHA-256) copy is stored.</li>
      </ul>
      <h3>Check it yourself</h3>
      <ul>
        <li>The app's page (http://127.0.0.1:47911 on your PC) shows <b>exactly</b> what it sends, live, and everything the game gives it.</li>
        <li>To understand the feed after a patch, the app reads the feed's <b>field list</b> that the game embeds in StarCitizen.exe (field names and numbers only) and keeps a copy in its settings folder. It doesn't change the game in any way.</li>
        <li>Turning on telemetry changes two things, both shown before you press the button: two lines in the game's <code>user.cfg</code> (<code>grpc.client.server.enabled=1</code> and <code>server.game.telemetry.enabled=1</code>) and one Windows setting (<code>GRPC_CLIENT_SERVER_ENABLED</code>). Delete the lines to switch it off.</li>
        <li>
          The source code is public: <a href={SOURCE} target="_blank" rel="noreferrer">github.com/SCDA-DS/crew-link</a>. The download is rebuilt from that code on every
          change and checked byte-for-byte; its SHA-256 is in <a href="/download/CrewLink.exe.sha256">CrewLink.exe.sha256</a>.
        </li>
      </ul>
      <p className="muted small">The telemetry feed is a Cloud Imperium feature. Crew Link is a fan-made tool and isn't endorsed by Cloud Imperium Games.</p>
    </section>
  );
}
