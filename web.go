package main

func webAsset(name string) ([]byte, bool) {
	data, ok := webAssets[name]
	return data, ok
}
