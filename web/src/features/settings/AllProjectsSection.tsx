import { type ReactNode, useId } from "react";
import { Link } from "react-router-dom";

interface AllProjectsSectionProps {
  to: string;
  page: string;
  children: ReactNode;
}

export function AllProjectsSection({ to, page, children }: AllProjectsSectionProps) {
  const headingId = useId();
  return (
    <section aria-labelledby={headingId} className="space-y-2">
      <h2 id={headingId} className="text-sm font-medium">
        Also active here, set up in{" "}
        <Link to={to} className="underline underline-offset-4">
          {page}
        </Link>
      </h2>
      {children}
    </section>
  );
}
