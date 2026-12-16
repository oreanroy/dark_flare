import { NavLink, Route, Routes } from "react-router-dom";
import Home from "./pages/Home.jsx";
import AddApplication from "./pages/AddApplication.jsx";
import ApplicationDetail from "./pages/ApplicationDetail.jsx";
import Detection from "./pages/Detection.jsx";

export default function App() {
  return (
    <div className="shell">
      <header className="topbar">
        <NavLink to="/" className="brand">
          <span className="mark" aria-hidden="true" />
          Dark Flare
        </NavLink>
        <nav>
          <NavLink to="/" end>
            Applications
          </NavLink>
          <NavLink to="/applications/new">Add application</NavLink>
        </nav>
      </header>
      <Routes>
        <Route path="/" element={<Home />} />
        <Route path="/applications/new" element={<AddApplication />} />
        <Route path="/applications/:id" element={<ApplicationDetail />} />
        <Route path="/applications/:id/detection" element={<Detection />} />
      </Routes>
    </div>
  );
}
