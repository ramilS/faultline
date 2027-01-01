import { Outlet, useParams } from "react-router-dom";

export function ProjectSettingsLayout() {
  const { slug } = useParams();
  return <Outlet key={slug} />;
}
