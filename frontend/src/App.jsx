import { NavLink, Route, Routes } from "react-router-dom";
import Home from "./pages/Home.jsx";
import AddApplication from "./pages/AddApplication.jsx";

export default function App() {
  return (
    <div className="shell">
      <header className="topbar">
        <NavLink to="/" className="brand">
          <span className="flare">Dark</span> Flare
        </NavLink>
        <nav>
          <NavLink to="/" end>
            Bench
          </NavLink>
          <NavLink to="/applications/new">Add application</NavLink>
        </nav>
      </header>
      <Routes>
        <Route path="/" element={<Home />} />
        <Route path="/applications/new" element={<AddApplication />} />
      </Routes>
    </div>
  );
}
