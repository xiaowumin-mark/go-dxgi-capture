package dxgicap

import "image"

func localizeDirtyRects(rects []image.Rectangle, region image.Rectangle) []image.Rectangle {
	if len(rects) == 0 {
		return nil
	}

	out := make([]image.Rectangle, 0, len(rects))
	for _, rect := range rects {
		rect = rect.Intersect(region)
		if rect.Empty() {
			continue
		}
		out = append(out, rect.Sub(region.Min))
	}
	return out
}

func localizeMoveRects(rects []MoveRect, region image.Rectangle) []MoveRect {
	if len(rects) == 0 {
		return nil
	}

	out := make([]MoveRect, 0, len(rects))
	for _, rect := range rects {
		source := image.Rectangle{
			Min: rect.Source,
			Max: rect.Source.Add(rect.Destination.Size()),
		}
		if !rect.Destination.In(region) || !source.In(region) {
			continue
		}
		out = append(out, MoveRect{
			Source:      rect.Source.Sub(region.Min),
			Destination: rect.Destination.Sub(region.Min),
		})
	}
	return out
}

func localizePointer(visible bool, position image.Point, region image.Rectangle) PointerInfo {
	if !visible || !position.In(region) {
		return PointerInfo{}
	}
	return PointerInfo{
		Visible:  true,
		Position: position.Sub(region.Min),
	}
}
