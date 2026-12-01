import DailyClient from "./DailyClient";

const TITLE = "Daily Guess Who Puzzle — CustomGuess";
const DESCRIPTION =
  "Play today's free daily Guess Who puzzle. One hidden character, 12 faces, six yes/no questions answered by AI from the picture. Make your guess, keep your streak, and share your score.";

export const metadata = {
  // absolute: the brief's exact title, without the root "%s | CustomGuess" template
  title: { absolute: TITLE },
  description: DESCRIPTION,
  alternates: {
    canonical: "/daily",
  },
  openGraph: {
    title: TITLE,
    description: DESCRIPTION,
    url: "/daily",
    siteName: "CustomGuess",
    type: "website",
    locale: "en_US",
  },
};

export default function DailyPage() {
  return <DailyClient />;
}
