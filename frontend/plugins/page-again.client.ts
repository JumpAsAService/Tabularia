// Back, or a link to something else, on a page that reads its address once: composables/pageAgain.ts.
import { followAddresses } from '~/composables/pageAgain'

export default defineNuxtPlugin(() => { followAddresses(useRouter()) })
