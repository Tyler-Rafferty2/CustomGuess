"use client";
import { useEffect, useRef, useState } from "react";

/*
  Adsterra ad slots.

  The tags are injected straight into the page (not into a srcdoc iframe:
  there the script sees `about:srcdoc` instead of customguess.com and serves
  nothing). Each banner script places its ad next to itself, so we append it
  inside the slot's container.

  Banner tags read a global `atOptions` when they run, so banner loads go through
  a queue: set atOptions, load the script, then let the next one go. Without it
  two slots mounting together could both read the last slot's options.

  Ads only load in production builds; in dev a labelled placeholder holds the
  same space, so local testing never generates impressions or clicks.
*/

const AD_HOST = "https://bauval.org";

const BANNERS = {
  rectangle: { key: "092f68875ee2fd0ea6f6232cac07ce5d", width: 300, height: 250 },
  mobile: { key: "6ec929eae6a2ff63d4a9b8701406da40", width: 320, height: 50 },
  leaderboard: { key: "e2d013af9370aa4d6e592809463c405c", width: 728, height: 90 },
};

const NATIVE_KEY = "a435ec292567a96eb33a13393dceeadb";

const ADS_ENABLED = process.env.NODE_ENV === "production";

// Width at which the 728x90 leaderboard fits; below it we use the 320x50 banner.
const LEADERBOARD_MIN_WIDTH = 768;

// Give up waiting on a script that never fires load/error (e.g. silently blocked).
const SCRIPT_TIMEOUT_MS = 5000;

let bannerQueue = Promise.resolve();

function queueBanner(container, { key, width, height }) {
  bannerQueue = bannerQueue.then(() => new Promise((resolve) => {
    if (!container.isConnected) return resolve();
    window.atOptions = { key, format: "iframe", height, width, params: {} };
    const script = document.createElement("script");
    script.src = `${AD_HOST}/22/${key}`;
    script.setAttribute("data-cfasync", "false");
    const timer = setTimeout(resolve, SCRIPT_TIMEOUT_MS);
    script.onload = script.onerror = () => { clearTimeout(timer); resolve(); };
    container.appendChild(script);
  }));
}

function AdLabel() {
  return (
    <span style={{
      display: "block",
      fontFamily: "'DM Sans', sans-serif",
      fontSize: "var(--text-xs, 11px)",
      fontWeight: 600,
      letterSpacing: "0.08em",
      textTransform: "uppercase",
      color: "var(--text-400)",
      marginBottom: "var(--s2, 8px)",
      textAlign: "center",
    }}>
      Advertisement
    </span>
  );
}

function DevPlaceholder({ width, height, label }) {
  return (
    <div style={{
      width, height, maxWidth: "100%",
      border: "1px dashed var(--border-strong)",
      borderRadius: "var(--r)",
      display: "flex", alignItems: "center", justifyContent: "center",
      fontFamily: "'DM Sans', sans-serif", fontSize: "var(--text-sm, 12px)",
      color: "var(--text-400)",
    }}>
      {label}
    </div>
  );
}

function Wrapper({ children, style }) {
  return (
    <aside aria-label="Advertisement" style={{
      display: "flex", flexDirection: "column", alignItems: "center",
      width: "100%", margin: "var(--s8, 32px) auto", ...style,
    }}>
      <AdLabel />
      {children}
    </aside>
  );
}

function BannerSlot({ size }) {
  const ref = useRef(null);
  const cfg = BANNERS[size];

  useEffect(() => {
    const container = ref.current;
    if (!ADS_ENABLED || !container) return;
    queueBanner(container, cfg);
    return () => { container.innerHTML = ""; };
  }, [cfg]);

  if (!ADS_ENABLED) return <DevPlaceholder width={cfg.width} height={cfg.height} label={`Ad ${cfg.width}×${cfg.height}`} />;
  return (
    <div
      ref={ref}
      style={{ width: cfg.width, height: cfg.height, maxWidth: "100%", overflow: "hidden" }}
    />
  );
}

/** 300x250 medium rectangle. */
export function AdRectangle({ style }) {
  return (
    <Wrapper style={style}>
      <BannerSlot size="rectangle" />
    </Wrapper>
  );
}

/** Responsive banner: 728x90 on wide screens, 320x50 on narrow ones. */
export function AdBanner({ style }) {
  const [size, setSize] = useState(null);

  useEffect(() => {
    const mq = window.matchMedia(`(min-width: ${LEADERBOARD_MIN_WIDTH}px)`);
    const pick = () => setSize(mq.matches ? "leaderboard" : "mobile");
    pick();
    mq.addEventListener("change", pick);
    return () => mq.removeEventListener("change", pick);
  }, []);

  return (
    <Wrapper style={style}>
      <style>{`
        .ad-banner-slot { min-height: 50px; }
        @media (min-width: ${LEADERBOARD_MIN_WIDTH}px) { .ad-banner-slot { min-height: 90px; } }
      `}</style>
      {/* Space is reserved before the size is known, so the page doesn't jump. */}
      <div className="ad-banner-slot" style={{ display: "flex", justifyContent: "center", width: "100%" }}>
        {size && <BannerSlot key={size} size={size} />}
      </div>
    </Wrapper>
  );
}

/** Native banner (row of image tiles). Adsterra fills the container div by id. */
export function AdNative({ style }) {
  const ref = useRef(null);

  useEffect(() => {
    const host = ref.current;
    if (!ADS_ENABLED || !host) return;
    // A fresh script element on every mount, so client-side navigation re-runs it.
    const script = document.createElement("script");
    script.async = true;
    script.src = `${AD_HOST}/21/${NATIVE_KEY}`;
    script.setAttribute("data-cfasync", "false");
    host.appendChild(script);
    return () => { script.remove(); };
  }, []);

  if (!ADS_ENABLED) {
    return (
      <Wrapper style={style}>
        <DevPlaceholder width="100%" height={160} label="Native ad" />
      </Wrapper>
    );
  }

  return (
    <Wrapper style={style}>
      <div ref={ref} style={{ width: "100%" }}>
        <div id={`container-${NATIVE_KEY}`} />
      </div>
    </Wrapper>
  );
}
