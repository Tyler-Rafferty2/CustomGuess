"use client";
import { useEffect, useRef, useState } from "react";

/*
  Adsterra ad slots.

  Each ad runs inside its own srcdoc iframe. Adsterra's "iframe sync" tags read a
  global `atOptions` and write the ad where the script runs, so two tags on one
  page would clash, and client-side navigation would never re-run them. A fresh
  iframe per slot isolates every tag and re-runs it on each mount.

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

const FRAME_HEAD =
  '<!DOCTYPE html><html><head><meta charset="utf-8"><base target="_blank">' +
  "<style>html,body{margin:0;padding:0;background:transparent;}</style></head><body>";

function bannerDoc({ key, width, height }) {
  const options = JSON.stringify({ key, format: "iframe", height, width, params: {} });
  return (
    FRAME_HEAD +
    "<style>html,body{overflow:hidden;}</style>" +
    `<script>atOptions = ${options};</script>` +
    `<script data-cfasync="false" src="${AD_HOST}/22/${key}"></script>` +
    "</body></html>"
  );
}

function nativeDoc() {
  return (
    FRAME_HEAD +
    `<script async data-cfasync="false" src="${AD_HOST}/21/${NATIVE_KEY}"></script>` +
    `<div id="container-${NATIVE_KEY}"></div>` +
    "</body></html>"
  );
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

function Wrapper({ children, style, showLabel = true }) {
  return (
    <aside aria-label="Advertisement" style={{
      display: "flex", flexDirection: "column", alignItems: "center",
      width: "100%", margin: "var(--s8, 32px) auto", ...style,
    }}>
      {showLabel && <AdLabel />}
      {children}
    </aside>
  );
}

function BannerFrame({ size }) {
  const { width, height } = BANNERS[size];
  if (!ADS_ENABLED) return <DevPlaceholder width={width} height={height} label={`Ad ${width}×${height}`} />;
  return (
    <iframe
      title="Advertisement"
      srcDoc={bannerDoc(BANNERS[size])}
      width={width}
      height={height}
      scrolling="no"
      style={{ border: 0, display: "block", maxWidth: "100%" }}
    />
  );
}

/** 300x250 medium rectangle. */
export function AdRectangle({ style }) {
  return (
    <Wrapper style={style}>
      <BannerFrame size="rectangle" />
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
        {size && <BannerFrame key={size} size={size} />}
      </div>
    </Wrapper>
  );
}

/** Native banner (row of image tiles); grows to fit what Adsterra renders. */
export function AdNative({ style }) {
  const frameRef = useRef(null);
  const [height, setHeight] = useState(0);

  useEffect(() => {
    const frame = frameRef.current;
    if (!frame) return;
    let observer;

    // srcdoc frames share our origin, so we can read the content height.
    const attach = () => {
      const doc = frame.contentDocument;
      const win = frame.contentWindow;
      if (!doc || !win || !doc.body) return;
      const measure = () => setHeight(doc.body.scrollHeight);
      measure();
      observer?.disconnect();
      observer = new win.ResizeObserver(measure);
      observer.observe(doc.body);
    };

    frame.addEventListener("load", attach);
    attach();
    return () => {
      frame.removeEventListener("load", attach);
      observer?.disconnect();
    };
  }, []);

  if (!ADS_ENABLED) {
    return (
      <Wrapper style={style}>
        <DevPlaceholder width="100%" height={160} label="Native ad" />
      </Wrapper>
    );
  }

  // The label stays hidden until an ad actually renders, so an unfilled slot leaves nothing behind.
  return (
    <Wrapper style={style} showLabel={height > 0}>
      <iframe
        ref={frameRef}
        title="Advertisement"
        srcDoc={nativeDoc()}
        scrolling="no"
        style={{ border: 0, display: "block", width: "100%", height }}
      />
    </Wrapper>
  );
}
