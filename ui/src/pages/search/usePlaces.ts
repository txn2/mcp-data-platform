import { useMemo } from "react";

import { usePortalAccess } from "@/hooks/usePortalAccess";
import { useReviews } from "@/lib/useReviews";
import { useAuthStore } from "@/stores/auth";
import { matchPlaces, placesFor, type Place } from "./places";

/** Every place this reader can open. */
export function usePlaces(): Place[] {
  const portal = usePortalAccess();
  const isAdmin = useAuthStore((s) => s.isAdmin());
  const reviews = useReviews();
  return useMemo(() => placesFor(portal, isAdmin, reviews), [portal, isAdmin, reviews]);
}

/** The ones that fit some words, the closest first. */
export function useMatchingPlaces(words: string): Place[] {
  const places = usePlaces();
  return useMemo(() => matchPlaces(places, words), [places, words]);
}
