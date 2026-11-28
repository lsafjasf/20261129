package lightfield

import "fmt"

// ExtractView samples one position in every microlens. The returned image has
// one pixel per microlens and preserves the sensor's row-major lens order.
func ExtractView(raw *GrayImage, array MicrolensArray, viewColumn, viewRow int) (*GrayImage, error) {
	if raw == nil {
		return nil, fmt.Errorf("raw image is nil")
	}
	if err := array.Validate(); err != nil {
		return nil, err
	}
	if _, err := array.Views.Coord(viewColumn, viewRow); err != nil {
		return nil, err
	}
	out, err := NewGray(array.Columns, array.Rows)
	if err != nil {
		return nil, err
	}
	for lensRow := 0; lensRow < array.Rows; lensRow++ {
		for lensColumn := 0; lensColumn < array.Columns; lensColumn++ {
			pos, err := array.SamplePosition(lensColumn, lensRow, viewColumn, viewRow)
			if err != nil {
				return nil, err
			}
			value, err := raw.Sample(pos.X, pos.Y)
			if err != nil {
				return nil, fmt.Errorf("lens (%d,%d), view (%d,%d): %w",
					lensColumn, lensRow, viewColumn, viewRow, err)
			}
			out.Pix[lensRow*out.Width+lensColumn] = value
		}
	}
	return out, nil
}

// ExtractAllViews returns views in view-grid row-major order.
func ExtractAllViews(raw *GrayImage, array MicrolensArray) ([]*GrayImage, error) {
	views := make([]*GrayImage, 0, array.Views.Count())
	for row := 0; row < array.Views.Rows; row++ {
		for column := 0; column < array.Views.Columns; column++ {
			view, err := ExtractView(raw, array, column, row)
			if err != nil {
				return nil, err
			}
			views = append(views, view)
		}
	}
	return views, nil
}
