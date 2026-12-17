import Image from "next/image";
import {ArrowRight, Clock3, CodeXml, LockKeyhole, Route} from "lucide-react";
import {CopyCommand} from "./landing-copy";
import {LandingWorkflow} from "./landing-workflow";
import {LandingHeader} from "./landing-header";
import {databaseBrands, databaseLogoPath} from "../lib/database-brands";
import "../app/landing.css";

const repository = "https://github.com/lelianto/dbraft";
const guide = repository + "/blob/main/docs/installation.md";
const command = "dbraft postgres -output backups/postgres.dump";

export default function Landing({googleSignup = false}: {googleSignup?: boolean}) {
  return <div className="dbraft-landing">
    <a className="skip-link" href="#landing-main">Skip to content</a>
    <LandingHeader>
      <div className="landing-container landing-nav">
        <a href="/" className="landing-brand" aria-label="DBRaft home">
          <Image src="/brand/dbraft-logo-dark.svg" width={146} height={45} alt="DBRaft" unoptimized priority/>
        </a>
        <nav aria-label="Main navigation">
          <a className="landing-nav-workflow" href="#workflow">Workflow</a>
          <a className="landing-nav-docs" href={guide}>Docs</a>
          <a href={repository}><CodeXml size={17} aria-hidden="true"/> GitHub</a>
          <a href="/dashboard" className="landing-nav-login">Sign in <ArrowRight size={15} aria-hidden="true"/></a>
        </nav>
      </div>
    </LandingHeader>
    <main id="landing-main">
      <section className="landing-hero">
        <div className="landing-container landing-hero-grid">
          <div>
            <p className="landing-kicker">Open-source database backup</p>
            <h1>Database backups <span>you can restore.</span></h1>
            <p className="landing-intro">Self-host DBRaft to schedule backups, keep encrypted archives in your own storage, and verify recovery before an outage.</p>
            <div className="landing-actions">
              <a className="landing-primary" href={googleSignup ? "/dashboard" : guide}>
                {googleSignup ? "Create workspace with Google" : "Get started"} <ArrowRight size={18} aria-hidden="true"/>
              </a>
              <a className="landing-secondary" href={repository}><CodeXml size={17} aria-hidden="true"/> View source</a>
            </div>
          </div>
          <LandingWorkflow/>
        </div>
      </section>
      <section className="landing-engines" aria-labelledby="landing-engines-heading">
        <div className="landing-container">
          <h2 id="landing-engines-heading">Supported databases</h2>
          <ul>
            {databaseBrands.map(({name, file, href, kind}) => <li key={name}>
              <a href={href} className="landing-engine" data-kind={kind}>
                <Image src={databaseLogoPath(file)} alt={kind === "symbol" ? "" : name}
                  width={kind === "symbol" ? 26 : 84} height={36} unoptimized/>
                {kind === "symbol" && <span>{name}</span>}
              </a>
            </li>)}
          </ul>
        </div>
      </section>
      <section className="landing-workflow landing-container" id="workflow">
        <div className="landing-section-title">
          <h2>From first export<br/> to a tested restore.</h2>
          <p>Start with the CLI. Use the dashboard to manage supported PostgreSQL and MongoDB connections, see backup status, and run restore drills.</p>
        </div>
        <div className="landing-capabilities">
          <article>
            <LockKeyhole aria-hidden="true"/>
            <h3>Choose your storage</h3>
            <p>Keep a local export or encrypt it with age before uploading through rclone. Verify the archive against a signed manifest before restore.</p>
          </article>
          <article>
            <Clock3 aria-hidden="true"/>
            <h3>Run on a schedule</h3>
            <p>Set an interval or a cron expression with your timezone. Check the worker's recent runs and open a completed backup in Recovery.</p>
          </article>
          <article>
            <Route aria-hidden="true"/>
            <h3>Plan PostgreSQL cutover</h3>
            <p>Mask data in isolation, resume from a checkpoint, and reconcile the target before switching the libpq route. Roll back when the verified state still matches.</p>
          </article>
        </div>
      </section>
      <section className="landing-start">
        <div className="landing-container landing-start-grid">
          <div><h2>Start with a local export.</h2><p>Use the CLI on a host that can reach your database.</p><a href={guide}>Read the installation guide <ArrowRight size={16} aria-hidden="true"/></a></div>
          <div className="landing-command"><code><span aria-hidden="true">$ </span>{command}</code><CopyCommand command={command}/></div>
        </div>
      </section>
    </main>
    <footer className="landing-footer">
      <div className="landing-container">
        <a href="/" className="landing-brand" aria-label="DBRaft home"><Image src="/brand/dbraft-logo-dark.svg" width={130} height={40} alt="DBRaft" unoptimized/></a>
        <nav aria-label="Footer navigation"><a href={repository}><CodeXml size={16} aria-hidden="true"/> GitHub</a><a href={guide}>Documentation</a><a href="/dashboard">Sign in with Google</a></nav>
      </div>
    </footer>
  </div>;
}
